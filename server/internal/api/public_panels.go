package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/msg"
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

// option reads one of w's options, or def when it is unset or of another type.
func option[T any](w panels.Widget, key string, def T) T {
	var m map[string]json.RawMessage
	if json.Unmarshal(w.Options, &m) != nil {
		return def
	}
	var v T
	if raw, ok := m[key]; !ok || json.Unmarshal(raw, &v) != nil {
		return def
	}
	return v
}

type actIn struct {
	Value   *int64 `json:"value"`
	Release bool   `json:"release"`
}

// send is one target's share of an action. duty marks a button's pwm target; sliders and
// number inputs always send pwm.set and need a PWM pin, as useTargetStatus pinProblem does.
type send struct {
	i     int
	value int64
	duty  bool
}

// plan turns one act request into what the widget allows: a switch takes 0 or 1, a button
// sends its scene (or, when momentary, the opposite on release), a slider or number input
// takes one value in its range. The error is for the visitor.
func plan(w panels.Widget, in actIn, lo, hi int64) ([]send, error) {
	var out []send
	switch w.Type {
	case "switch":
		if in.Release || in.Value == nil || (*in.Value != 0 && *in.Value != 1) {
			return nil, errors.New("a switch takes value 0 or 1")
		}
		for i := range w.Targets {
			out = append(out, send{i: i, value: *in.Value})
		}
	case "button":
		if in.Value != nil {
			return nil, errors.New("a button takes no value")
		}
		if in.Release && !option(w, "momentary", false) {
			return nil, errors.New("this button is not momentary")
		}
		for i, t := range w.Targets {
			if t.Value == nil {
				continue
			}
			v := *t.Value
			if in.Release {
				v = 1 // the opposite of the press, as Button.tsx sends it
				if t.PWM || *t.Value != 0 {
					v = 0
				}
			}
			out = append(out, send{i: i, value: v, duty: t.PWM})
		}
	case "slider", "number":
		if in.Release || in.Value == nil || *in.Value < lo || *in.Value > hi {
			return nil, fmt.Errorf("value must be %d to %d", lo, hi)
		}
		for i := range w.Targets {
			out = append(out, send{i: i, value: *in.Value})
		}
	default:
		return nil, errors.New("this widget takes no action")
	}
	return out, nil
}

// perform sends one target's share and returns "" or a message for the visitor. Messages
// name no device and never pass on an internal error. Controls never change pin modes.
func perform(ctx context.Context, d Deps, org, by, typ string, t panels.Target, s send) string {
	if t.Param != "" {
		if s.value < math.MinInt32 || s.value > math.MaxInt32 {
			return "value is outside the parameter's range"
		}
		_, err := d.Loops.SetParam(ctx, org, t.Device, t.Param, int32(s.value), by)
		switch {
		case err == nil:
			return ""
		case errors.Is(err, loops.ErrOutOfRange):
			return "value is outside the parameter's range"
		case errors.Is(err, loops.ErrNotFound), errors.Is(err, loops.ErrUnknownParam):
			return "parameter not available"
		}
		d.Log.Error("public act: param", "err", err)
		return "could not send"
	}
	if t.Pin == nil {
		return "this target takes no action"
	}
	ps, err := d.Pins.List(ctx, org, t.Device)
	if err != nil {
		d.Log.Error("public act: pins", "err", err)
		return "could not send"
	}
	var mode msg.Mode
	for _, p := range ps {
		if p.Pin == *t.Pin {
			mode = p.ReportedMode
		}
	}
	pwm := s.duty || typ == "slider" || typ == "number"
	name, args, want := "pin.write", fmt.Sprintf(`{"p":%d,"v":%d}`, *t.Pin, s.value), msg.ModeOutput
	if pwm {
		name, args, want = "pwm.set", fmt.Sprintf(`{"p":%d,"duty":%d}`, *t.Pin, s.value), msg.ModePWM
	}
	if mode != want {
		return fmt.Sprintf("pin %d is not set to %s", *t.Pin, want)
	}
	_, err = d.Commands.Create(ctx, org, t.Device, commands.New{Name: name, Args: json.RawMessage(args), CreatedBy: by})
	switch {
	case err == nil:
		return ""
	case errors.Is(err, commands.ErrFeatureAbsent):
		return "the device's firmware cannot do this"
	case errors.Is(err, commands.ErrNotFound):
		return "device not available"
	case errors.Is(err, commands.ErrInvalid), errors.Is(err, commands.ErrDevice):
		return "the device does not take this value"
	}
	d.Log.Error("public act: command", "err", err)
	return "could not send"
}

func actPublicPanel(d Deps, perLink, perIP *httpserver.Limiter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		// The IP goes first: a refused IP must not spend the link's shared budget.
		if !perIP.Take(httpserver.ClientIP(r.Context()), now) || !perLink.Take(chi.URLParam(r, "token"), now) {
			perIP.Refuse(w)
			return
		}
		sh, open, ok := shared(w, r, d)
		if !ok {
			return
		}
		wg, found := sh.Widget(open, chi.URLParam(r, "wid"))
		if !found || panels.Registry[wg.Type].Kind != "control" {
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such control on this link")
			return
		}
		var in actIn
		if !httpserver.ReadJSON(w, r, &in, 1<<10) {
			return
		}
		lo, hi, err := bounds(r.Context(), d, sh.OrgID, wg)
		if err != nil {
			internal(w, d.Log, "public act bounds", err)
			return
		}
		sends, err := plan(wg, in, lo, hi)
		if err != nil {
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "invalid_value", err.Error())
			return
		}
		by := "panel:" + sh.ID + "/public"
		failed := []map[string]string{}
		for _, s := range sends {
			if m := perform(r.Context(), d, sh.OrgID, by, wg.Type, wg.Targets[s.i], s); m != "" {
				failed = append(failed, map[string]string{"ref": panels.Ref(wg, s.i), "message": m})
			}
		}
		what := "press"
		switch {
		case in.Release:
			what = "release"
		case in.Value != nil:
			what = fmt.Sprintf("value %d", *in.Value)
		}
		d.Panels.Audit.Record(r.Context(), audit.Event{OrgID: sh.OrgID, Kind: audit.PanelPublicAct, ActorID: by, SubjectID: sh.ID,
			Detail: fmt.Sprintf("widget %s: %s, %d failed", wg.ID, what, len(failed))})
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"failed": failed})
	})
}
