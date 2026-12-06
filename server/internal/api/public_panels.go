package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/panels"
	"github.com/machiot/machiot/server/internal/users"
)

// The public routes carry no session: the token in the path picks the panel, and an unlock
// cookie, scoped to that path, lifts the visitor to the password level.
const (
	publicCookie = "machiot_panel"
	unlockTTL    = 12 * time.Hour
	maxFails     = 10
	lockFor      = 15 * time.Minute
)

// lockout counts failed unlocks per link and IP; the tenth locks the pair out for lockFor.
// ponytail: in memory, one mutex, swept on each failure; a restart forgets lockouts. Move it to
// the database if machiotd ever runs as several replicas.
type lockout struct {
	mu    sync.Mutex
	fails map[string]*strike
}

type strike struct {
	n     int
	last  time.Time
	until time.Time
}

// wait is how long key must still wait; 0 when it may try.
func (l *lockout) wait(key string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.fails[key]; s != nil && now.Before(s.until) {
		return s.until.Sub(now)
	}
	return 0
}

func (l *lockout) fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.strike(key, now)
}

// take reserves an attempt before the slow hash runs, so parallel guesses cannot all pass the
// check first. It returns the wait when key is locked out; otherwise it counts the attempt as a
// failure, which clear undoes on success.
func (l *lockout) take(key string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.fails[key]; s != nil && now.Before(s.until) {
		return s.until.Sub(now)
	}
	l.strike(key, now)
	return 0
}

func (l *lockout) strike(key string, now time.Time) {
	for k, s := range l.fails {
		if now.Sub(s.last) > lockFor && !now.Before(s.until) {
			delete(l.fails, k)
		}
	}
	s := l.fails[key]
	if s == nil {
		s = &strike{}
		l.fails[key] = s
	}
	s.n++
	s.last = now
	if s.n >= maxFails {
		s.n, s.until = 0, now.Add(lockFor)
	}
}

func (l *lockout) clear(key string) {
	l.mu.Lock()
	delete(l.fails, key)
	l.mu.Unlock()
}

// cookieMAC signs an unlock of one panel at one epoch until exp. The key is the password hash:
// it survives restarts and needs no new secret, and a new password both changes it and bumps the epoch.
func cookieMAC(sh panels.Shared, exp int64) string {
	m := hmac.New(sha256.New, []byte(sh.PwHash))
	fmt.Fprintf(m, "%s|%d|%d", sh.ID, sh.Epoch, exp)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// unlocked reports whether r carries a valid, unexpired unlock cookie for sh.
func unlocked(r *http.Request, sh panels.Shared, now time.Time) bool {
	if sh.PwHash == "" {
		return false
	}
	c, err := r.Cookie(publicCookie)
	if err != nil {
		return false
	}
	exp, mac, ok := strings.Cut(c.Value, ".")
	n, err := strconv.ParseInt(exp, 10, 64)
	if !ok || err != nil || now.Unix() >= n {
		return false
	}
	return hmac.Equal([]byte(mac), []byte(cookieMAC(sh, n)))
}

// shared loads the panel behind {token} and whether the visitor has unlocked it. A missing,
// regenerated or fully hidden link has answered 404 link_gone when ok is false.
func shared(w http.ResponseWriter, r *http.Request, d Deps) (sh panels.Shared, open, ok bool) {
	sh, err := d.Panels.ByToken(r.Context(), chi.URLParam(r, "token"))
	if errors.Is(err, panels.ErrNotFound) {
		httpserver.WriteError(w, http.StatusNotFound, "link_gone", "This link no longer works")
		return sh, false, false
	}
	if err != nil {
		internal(w, d.Log, "public panel", err)
		return sh, false, false
	}
	return sh, unlocked(r, sh, time.Now()), true
}

// publicWidgets is the visitor's widgets, with slider and number ranges filled in.
func publicWidgets(ctx context.Context, d Deps, sh panels.Shared, open bool) ([]panels.PublicWidget, error) {
	ws := sh.Widgets(open)
	out := panels.Public(ws)
	for i, w := range ws {
		if w.Type != "slider" && w.Type != "number" {
			continue
		}
		lo, hi, err := bounds(ctx, d, sh.OrgID, w)
		if err != nil {
			return nil, err
		}
		out[i].Min, out[i].Max = &lo, &hi
	}
	return out, nil
}

// bounds is a control's value range: 0..1000, narrowed to every param target's range, as the
// builder's useBounds does. A loop that is gone narrows nothing.
func bounds(ctx context.Context, d Deps, org string, w panels.Widget) (int64, int64, error) {
	lo, hi := int64(0), int64(1000)
	for _, t := range w.Targets {
		if t.Param == "" {
			continue
		}
		l, err := d.Loops.Get(ctx, org, t.Device)
		if errors.Is(err, loops.ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, 0, err
		}
		for _, p := range l.Params {
			if p.Name == t.Param {
				lo, hi = max(lo, int64(p.Min)), min(hi, int64(p.Max))
			}
		}
	}
	return lo, hi, nil
}

func getPublicPanel(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sh, open, ok := shared(w, r, d)
		if !ok {
			return
		}
		ws, err := publicWidgets(r.Context(), d, sh, open)
		if err != nil {
			internal(w, d.Log, "public panel widgets", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"name": sh.Name, "locked": sh.Locked(open), "widgets": ws})
	})
}

func unlockPublicPanel(d Deps, locks *lockout) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sh, _, ok := shared(w, r, d)
		if !ok {
			return
		}
		var in struct {
			Password string `json:"password"`
		}
		if !httpserver.ReadJSON(w, r, &in, 4<<10) {
			return
		}
		if sh.PwHash == "" {
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "no_password", "This link has no password")
			return
		}
		token := chi.URLParam(r, "token")
		key := token + "|" + httpserver.ClientIP(r.Context())
		now := time.Now()
		if wait := locks.take(key, now); wait > 0 {
			mins, unit := int(math.Ceil(wait.Minutes())), "minutes"
			if mins == 1 {
				unit = "minute"
			}
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			httpserver.WriteError(w, http.StatusTooManyRequests, "too_many_attempts", fmt.Sprintf("Too many attempts, try again in %d %s", mins, unit))
			return
		}
		right := false
		if len(in.Password) <= users.MaxPasswordLen {
			var err error
			if right, err = users.VerifyPassword(sh.PwHash, in.Password); err != nil {
				internal(w, d.Log, "public unlock", err)
				return
			}
		}
		if !right {
			httpserver.WriteError(w, http.StatusUnauthorized, "wrong_password", "Wrong password")
			return
		}
		locks.clear(key)
		exp := now.Add(unlockTTL).Unix()
		http.SetCookie(w, &http.Cookie{
			Name: publicCookie, Value: fmt.Sprintf("%d.%s", exp, cookieMAC(sh, exp)),
			Path: "/api/v1/public/panels/" + token, MaxAge: int(unlockTTL.Seconds()),
			HttpOnly: true, Secure: !d.Cfg.Server.DevMode, SameSite: http.SameSiteStrictMode,
		})
		w.WriteHeader(http.StatusNoContent)
	})
}
