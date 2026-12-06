package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/panels"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/telemetry"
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

func getPublicPanel(d Deps, reads *httpserver.Limiter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !reads.Take(httpserver.ClientIP(r.Context()), time.Now()) {
			reads.Refuse(w)
			return
		}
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

func unlockPublicPanel(d Deps, locks *lockout, reads *httpserver.Limiter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !reads.Take(httpserver.ClientIP(r.Context()), time.Now()) {
			reads.Refuse(w)
			return
		}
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
	i       int
	value   int64
	duty    bool
	release bool // a momentary button let go: a loop input pin goes back to the hardware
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
			out = append(out, send{i: i, value: v, duty: t.PWM, release: in.Release})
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
	if m, done := force(ctx, d, org, by, t, s); done {
		return m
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

// force presses a pin the device's loop reads (loop.force), as the physical input would.
// done is false when the loop does not read the pin: perform then writes it as an output.
func force(ctx context.Context, d Deps, org, by string, t panels.Target, s send) (string, bool) {
	l, err := d.Loops.Get(ctx, org, t.Device)
	if errors.Is(err, loops.ErrNotFound) {
		return "", false
	}
	if err != nil {
		d.Log.Error("public act: loop", "err", err)
		return "could not send", true
	}
	var g loops.Graph
	_ = json.Unmarshal(l.Graph, &g)
	if !slices.ContainsFunc(loops.InputsOf(g), func(in loops.Input) bool { return in.Pin == int32(*t.Pin) }) {
		return "", false
	}
	var v *int32
	if !s.release {
		if s.value < 0 || s.value > 4095 {
			return "the device does not take this value", true
		}
		n := int32(s.value)
		v = &n
	}
	err = d.Loops.Force(ctx, org, t.Device, int32(*t.Pin), v, by)
	switch {
	case err == nil:
		return "", true
	case errors.Is(err, commands.ErrFeatureAbsent):
		return "", false // a direct build: the pin is its own
	case errors.Is(err, loops.ErrOutOfRange):
		return "the device does not take this value", true
	case errors.Is(err, loops.ErrNotFound):
		return "device not available", true
	}
	d.Log.Error("public act: force", "err", err)
	return "could not send", true
}

func actPublicPanel(d Deps, perLink, perIP *httpserver.Limiter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		// The IP goes first: a refused IP must not spend the link's shared budget.
		if !perIP.Take(httpserver.ClientIP(r.Context()), now) {
			perIP.Refuse(w)
			return
		}
		if !perLink.Take(chi.URLParam(r, "token"), now) {
			perLink.Refuse(w)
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
		ctx := audit.WithActor(r.Context(), by)
		failed := []map[string]string{}
		for _, s := range sends {
			if m := perform(ctx, d, sh.OrgID, by, wg.Type, wg.Targets[s.i], s); m != "" {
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
		d.Panels.Audit.Record(ctx, audit.Event{OrgID: sh.OrgID, Kind: audit.PanelPublicAct, ActorID: by, SubjectID: sh.ID,
			Detail: fmt.Sprintf("widget %s: %s, %d failed", wg.ID, what, len(failed))})
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"failed": failed})
	})
}

// maxLivePerIP caps open public live sockets per client IP.
const maxLivePerIP = 5

// connCap counts open public sockets per IP.
// ponytail: in memory per process; several replicas each allow maxLivePerIP.
type connCap struct {
	mu sync.Mutex
	n  map[string]int
}

func (c *connCap) acquire(ip string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n[ip] >= maxLivePerIP {
		return false
	}
	if c.n == nil {
		c.n = map[string]int{}
	}
	c.n[ip]++
	return true
}

func (c *connCap) release(ip string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n[ip]--; c.n[ip] <= 0 {
		delete(c.n, ip)
	}
}

// liveValue is one ref's current value. V is nil until the device has reported one;
// presence and loop targets are 1 (online, running) or 0.
type liveValue struct {
	V      *float64 `json:"v"`
	Online bool     `json:"online"`
}

// publicFrame is one public live message. The first, and one every liveEvery, holds every ref;
// the rest hold the refs an event changed.
type publicFrame struct {
	Values map[string]liveValue `json:"values"`
}

type refTarget struct {
	ref string
	t   panels.Target
}

// targetsOf groups the visitor's targets by device; the socket follows exactly these devices.
func targetsOf(ws []panels.Widget) map[string][]refTarget {
	m := map[string][]refTarget{}
	for _, w := range ws {
		for i, t := range w.Targets {
			m[t.Device] = append(m[t.Device], refTarget{panels.Ref(w, i), t})
		}
	}
	return m
}

func num(f float64) *float64 { return &f }

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// deviceValues reads the current value of every target on one device into out.
// ponytail: telemetry reads the last 15 minutes raw and keeps the last point; add a
// latest-value query to telemetry if public panels with many sockets show up in profiles.
func deviceValues(ctx context.Context, d Deps, org, dev string, rts []refTarget, out map[string]liveValue) error {
	dv, err := d.Devices.Get(ctx, org, dev)
	if err != nil && !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	online := err == nil && dv.Online
	var ps []pins.Pin
	var lp *loops.Loop
	for _, rt := range rts {
		t, v := rt.t, liveValue{Online: online}
		switch {
		case t.Presence:
			v.V = num(b2f(online))
		case t.Pin != nil:
			if ps == nil {
				if ps, err = d.Pins.List(ctx, org, dev); err != nil {
					return err
				}
			}
			for _, p := range ps {
				if p.Pin == *t.Pin && p.ReportedValue != nil {
					v.V = num(float64(*p.ReportedValue))
				}
			}
		case t.Loop || t.Param != "":
			if lp == nil {
				l, err := d.Loops.Get(ctx, org, dev)
				if err != nil && !errors.Is(err, loops.ErrNotFound) {
					return err
				}
				lp = &l
			}
			if t.Loop && lp.ReportedState != "" {
				v.V = num(b2f(lp.ReportedState == "run"))
			}
			for _, p := range lp.Params {
				if p.Name == t.Param {
					v.V = num(float64(p.Value))
				}
			}
		case t.Telemetry != "":
			now := time.Now()
			series, _, err := d.Telemetry.Query(ctx, org, dev, []string{t.Telemetry}, now.Add(-15*time.Minute), now, 0)
			if err != nil {
				return err
			}
			if len(series) > 0 && len(series[0].Points) > 0 {
				v.V = num(series[0].Points[len(series[0].Points)-1].V)
			}
		}
		out[rt.ref] = v
	}
	return nil
}

// telemetryValues maps one telemetry or stats event onto the refs that read its keys.
func telemetryValues(rts []refTarget, data any) map[string]liveValue {
	out := map[string]liveValue{}
	tm, ok := data.(live.Telemetry)
	if !ok {
		return out
	}
	for _, rt := range rts {
		if v, ok := tm.Values[rt.t.Telemetry]; ok && rt.t.Telemetry != "" {
			out[rt.ref] = liveValue{V: num(v), Online: true}
		}
	}
	return out
}

func writeFrame(ctx context.Context, c *websocket.Conn, vals map[string]liveValue) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, c, publicFrame{Values: vals})
}

// livePublicPanel streams the visitor's refs only. A change to the panel, its sharing or the
// visitor's cookie closes the socket with 1008; the page then refetches the panel and reconnects.
func livePublicPanel(d Deps, reads *httpserver.Limiter, conns *connCap) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := httpserver.ClientIP(r.Context())
		if !reads.Take(ip, time.Now()) {
			reads.Refuse(w)
			return
		}
		if !conns.acquire(ip) {
			httpserver.WriteError(w, http.StatusTooManyRequests, "too_many_connections", "too many open live connections")
			return
		}
		defer conns.release(ip)
		sh, open, ok := shared(w, r, d)
		if !ok {
			return
		}
		ws := sh.Widgets(open)
		byDev := targetsOf(ws)
		events, stop := d.Hub.Follow(sh.OrgID, slices.Collect(maps.Keys(byDev))...)
		defer stop()
		c, err := websocket.Accept(w, r, nil) // same-origin only, like /api/v1/live
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := c.CloseRead(r.Context())
		token := chi.URLParam(r, "token")
		// still re-reads the link: same epoch, same served levels, same unlock state, same widgets.
		still := func() bool {
			now, err := d.Panels.ByToken(ctx, token)
			return err == nil && now.Epoch == sh.Epoch && now.Display == sh.Display && now.Controls == sh.Controls &&
				unlocked(r, now, time.Now()) == open && reflect.DeepEqual(now.Widgets(open), ws)
		}
		snapshot := func() bool {
			vals := map[string]liveValue{}
			for dev, rts := range byDev {
				if err := deviceValues(ctx, d, sh.OrgID, dev, rts, vals); err != nil {
					d.Log.Error("public live", "err", err)
					c.Close(websocket.StatusInternalError, "try again")
					return false
				}
			}
			return writeFrame(ctx, c, vals) == nil
		}
		if !snapshot() {
			return
		}
		tick := time.NewTicker(liveEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-d.Draining:
				c.Close(websocket.StatusGoingAway, "server shutting down")
				return
			case e, ok := <-events:
				if !ok {
					c.Close(websocket.StatusTryAgainLater, "too slow: reconnect")
					return
				}
				var vals map[string]liveValue
				switch e.Type {
				case live.TypePanel:
					if ev, _ := e.Data.(panels.Event); ev.ID == sh.ID && !still() {
						c.Close(websocket.StatusPolicyViolation, "link changed")
						return
					}
				case live.TypeTelemetry, live.TypeStats:
					vals = telemetryValues(byDev[e.DeviceID], e.Data)
				case live.TypePresence, live.TypePins, live.TypeLoop:
					if rts := byDev[e.DeviceID]; len(rts) > 0 {
						vals = map[string]liveValue{}
						if err := deviceValues(ctx, d, sh.OrgID, e.DeviceID, rts, vals); err != nil {
							d.Log.Error("public live", "err", err)
							c.Close(websocket.StatusInternalError, "try again")
							return
						}
					}
				}
				if len(vals) > 0 && writeFrame(ctx, c, vals) != nil {
					return
				}
			case <-tick.C:
				if !still() {
					c.Close(websocket.StatusPolicyViolation, "link changed")
					return
				}
				// A full frame each tick catches anything an event missed, such as a dropped event.
				if !snapshot() {
					return
				}
			}
		}
	})
}

var chartRanges = map[string]time.Duration{
	"15m": 15 * time.Minute, "1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour,
}

// seriesPublicPanel serves one allowed chart over its own range option (default 1h), raw up to
// 15 minutes and about 240 buckets beyond, like the web app's stepFor.
func seriesPublicPanel(d Deps, reads *httpserver.Limiter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !reads.Take(httpserver.ClientIP(r.Context()), time.Now()) {
			reads.Refuse(w)
			return
		}
		sh, open, ok := shared(w, r, d)
		if !ok {
			return
		}
		wg, found := sh.Widget(open, chi.URLParam(r, "wid"))
		if !found || wg.Type != "chart" {
			httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such chart on this link")
			return
		}
		span, ok := chartRanges[option(wg, "range", "1h")]
		if !ok {
			span = time.Hour
		}
		var step time.Duration
		if span > 15*time.Minute {
			step = (span / 240).Round(time.Second)
		}
		to := time.Now()
		out := []map[string]any{}
		for i, t := range wg.Targets {
			series, _, err := d.Telemetry.Query(r.Context(), sh.OrgID, t.Device, []string{t.Telemetry}, to.Add(-span), to, step)
			if err != nil {
				internal(w, d.Log, "public series", err)
				return
			}
			pts := []telemetry.Point{}
			if len(series) > 0 {
				pts = series[0].Points
			}
			out = append(out, map[string]any{"ref": panels.Ref(wg, i), "points": pts})
		}
		w.Header().Set("Cache-Control", "no-store")
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"series": out})
	})
}
