package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/panels"
)

const sharePW = "correct horse battery"

func pinNo(n int) *int { return &n }

// publicDoc has three display widgets (v, t, c) and three controls (s, b, l) on dev.
func publicDoc(dev string) panels.Doc {
	one := int64(1)
	return panels.Doc{Widgets: []panels.Widget{
		{ID: "v", Type: "value", Title: "Level", Layout: panels.Layout{X: 0, Y: 0, W: 3, H: 2}, Targets: []panels.Target{{Device: dev, Telemetry: "adc.34"}}},
		{ID: "t", Type: "text", Title: "Note", Layout: panels.Layout{X: 3, Y: 0, W: 3, H: 2}, Targets: []panels.Target{}, Options: json.RawMessage(`{"body":"hello"}`)},
		{ID: "s", Type: "switch", Title: "Pump", Layout: panels.Layout{X: 6, Y: 0, W: 3, H: 2}, Targets: []panels.Target{{Device: dev, Pin: pinNo(4)}}},
		{ID: "b", Type: "button", Title: "Flush", Layout: panels.Layout{X: 9, Y: 0, W: 3, H: 2}, Targets: []panels.Target{{Device: dev, Pin: pinNo(5), Value: &one}}, Options: json.RawMessage(`{"momentary":true}`)},
		{ID: "l", Type: "slider", Title: "Fan", Layout: panels.Layout{X: 0, Y: 2, W: 4, H: 2}, Targets: []panels.Target{{Device: dev, Pin: pinNo(18)}}},
		{ID: "c", Type: "chart", Title: "Trend", Layout: panels.Layout{X: 4, Y: 2, W: 6, H: 4}, Targets: []panels.Target{{Device: dev, Telemetry: "adc.34"}}},
	}}
}

// sharedPanel saves doc on a new panel, turns its link on with in, and returns the panel id and token.
func sharedPanel(t *testing.T, f *fixture, doc panels.Doc, in panels.SharingInput) (string, string) {
	t.Helper()
	f.deps.Panels.PublicSharing = panels.CapFull
	p, err := f.deps.Panels.Create(ctx, f.org, "user:t", "Greenhouse", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.deps.Panels.Save(ctx, f.org, "user:t", p.ID, panels.Input{Name: "Greenhouse", Doc: doc, Version: p.Version}); err != nil {
		t.Fatal(err)
	}
	in.Link = true
	sh, err := f.deps.Panels.SetSharing(ctx, f.org, p.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	return p.ID, sh.Token
}

// pub sends a request with no credentials but an optional Cookie header; it also returns the raw body.
func pub(t *testing.T, f *fixture, method, path, cookie, body string) (reply, string) {
	t.Helper()
	req, _ := http.NewRequest(method, f.srv.URL+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	res, err := f.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := reply{status: res.StatusCode, header: res.Header}
	_ = json.Unmarshal(raw, &out.body)
	return out, string(raw)
}

// unlock posts the password and returns the "name=value" part of the cookie it sets.
func unlock(t *testing.T, f *fixture, tok, pw string) string {
	t.Helper()
	r, _ := pub(t, f, http.MethodPost, "/api/v1/public/panels/"+tok+"/unlock", "", `{"password":"`+pw+`"}`)
	if r.status != http.StatusNoContent {
		t.Fatalf("unlock = %d %v", r.status, r.body)
	}
	c, _, _ := strings.Cut(r.header.Get("Set-Cookie"), ";")
	return c
}

func widgetIDs(r reply) string {
	ws, _ := r.body["widgets"].([]any)
	var s []string
	for _, w := range ws {
		s = append(s, w.(map[string]any)["id"].(string))
	}
	return strings.Join(s, " ")
}

func TestPublicPanelLevels(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	const all, disp, ctrl = "v t s b l c", "v t c", "s b l"
	for _, c := range []struct{ display, controls, public, unlocked string }{
		{panels.Everyone, panels.Everyone, all, all},
		{panels.Everyone, panels.Password, disp, all},
		{panels.Everyone, panels.Hidden, disp, disp},
		{panels.Password, panels.Everyone, ctrl, all},
		{panels.Password, panels.Password, "", all},
		{panels.Password, panels.Hidden, "", disp},
		{panels.Hidden, panels.Everyone, ctrl, ctrl},
		{panels.Hidden, panels.Password, "", ctrl},
		{panels.Hidden, panels.Hidden, "", ""},
	} {
		t.Run(c.display+"/"+c.controls, func(t *testing.T) {
			pw := sharePW
			_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Password: &pw, Display: c.display, Controls: c.controls})
			base := "/api/v1/public/panels/" + tok
			if c.unlocked == "" {
				if r, _ := pub(t, f, http.MethodGet, base, "", ""); r.status != http.StatusNotFound || r.body["code"] != "link_gone" || r.body["message"] != "This link no longer works" {
					t.Fatalf("nothing shared = %d %v", r.status, r.body)
				}
				return
			}
			r, raw := pub(t, f, http.MethodGet, base, "", "")
			if r.status != http.StatusOK || widgetIDs(r) != c.public || r.body["locked"] != (c.public != c.unlocked) || r.body["name"] != "Greenhouse" {
				t.Fatalf("public = %d %v", r.status, r.body)
			}
			for _, leak := range []string{dev, "tank", "1.0.0", "esp32"} {
				if strings.Contains(raw, leak) {
					t.Fatalf("public body has %q: %s", leak, raw)
				}
			}
			if r, _ := pub(t, f, http.MethodPost, base+"/unlock", "", `{"password":"wrong password!"}`); r.status != http.StatusUnauthorized || r.body["message"] != "Wrong password" {
				t.Fatalf("wrong password = %d %v", r.status, r.body)
			}
			if r, _ := pub(t, f, http.MethodGet, base, "machiot_panel=1.forged", ""); widgetIDs(r) != c.public {
				t.Fatalf("forged cookie = %v", r.body)
			}
			r, _ = pub(t, f, http.MethodGet, base, unlock(t, f, tok, sharePW), "")
			if widgetIDs(r) != c.unlocked || r.body["locked"] != false {
				t.Fatalf("unlocked = %v", r.body)
			}
		})
	}
}

func TestPublicPanelCookie(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	pw := sharePW
	id, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Password: &pw, Display: panels.Everyone, Controls: panels.Password})
	base := "/api/v1/public/panels/" + tok

	r, _ := pub(t, f, http.MethodPost, base+"/unlock", "", `{"password":"`+sharePW+`"}`)
	set := r.header.Get("Set-Cookie")
	for _, want := range []string{"machiot_panel=", "HttpOnly", "Secure", "SameSite=Strict", "Path=" + base, "Max-Age=43200"} {
		if !strings.Contains(set, want) {
			t.Fatalf("Set-Cookie %q lacks %q", set, want)
		}
	}
	cookie, _, _ := strings.Cut(set, ";")
	if r, _ := pub(t, f, http.MethodGet, base, cookie, ""); r.body["locked"] != false {
		t.Fatalf("with cookie = %v", r.body)
	}

	// A new password bumps the epoch: the old cookie no longer unlocks.
	next := "another long password"
	if _, err := f.deps.Panels.SetSharing(ctx, f.org, id, panels.SharingInput{Link: true, Password: &next, Display: panels.Everyone, Controls: panels.Password}); err != nil {
		t.Fatal(err)
	}
	if r, _ := pub(t, f, http.MethodGet, base, cookie, ""); r.body["locked"] != true {
		t.Fatalf("after password change = %v", r.body)
	}

	// Regenerate: the old token is gone.
	if _, err := f.deps.Panels.Regenerate(ctx, f.org, id); err != nil {
		t.Fatal(err)
	}
	if r, _ := pub(t, f, http.MethodGet, base, "", ""); r.status != http.StatusNotFound || r.body["code"] != "link_gone" {
		t.Fatalf("after regenerate = %d %v", r.status, r.body)
	}
}

func TestPublicPanelLockout(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	pw := sharePW
	_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Password: &pw, Display: panels.Everyone, Controls: panels.Password})
	path := "/api/v1/public/panels/" + tok + "/unlock"
	for i := range 10 {
		if r, _ := pub(t, f, http.MethodPost, path, "", `{"password":"wrong password!"}`); r.status != http.StatusUnauthorized {
			t.Fatalf("attempt %d = %d", i+1, r.status)
		}
	}
	r, _ := pub(t, f, http.MethodPost, path, "", `{"password":"`+sharePW+`"}`)
	if r.status != http.StatusTooManyRequests || r.body["code"] != "too_many_attempts" ||
		r.body["message"] != "Too many attempts, try again in 15 minutes" || r.header.Get("Retry-After") != "900" {
		t.Fatalf("locked out = %d %v %q", r.status, r.body, r.header.Get("Retry-After"))
	}

	_, open := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Display: panels.Everyone, Controls: panels.Hidden})
	if r, _ := pub(t, f, http.MethodPost, "/api/v1/public/panels/"+open+"/unlock", "", `{"password":"anything at all"}`); r.status != http.StatusUnprocessableEntity || r.body["code"] != "no_password" {
		t.Fatalf("no password = %d %v", r.status, r.body)
	}
}

func TestLockoutMinutes(t *testing.T) {
	l := &lockout{fails: map[string]*strike{}}
	now := time.Now()
	for range 10 {
		l.fail("k", now)
	}
	if w := l.wait("k", now.Add(14*time.Minute+30*time.Second)); w != 30*time.Second {
		t.Fatalf("wait = %v", w)
	}
	if l.wait("k", now.Add(lockFor)) != 0 || l.wait("other", now) != 0 {
		t.Fatal("lockout outlived its window or leaked to another key")
	}
	l.clear("k")
	if len(l.fails) != 0 {
		t.Fatal("clear kept the entry")
	}
}

func TestPublicPanelLockoutParallel(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	pw := sharePW
	_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Password: &pw, Display: panels.Everyone, Controls: panels.Password})
	path := "/api/v1/public/panels/" + tok + "/unlock"
	var mu sync.Mutex
	got := map[int]int{}
	var wg sync.WaitGroup
	for range 15 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, _ := pub(t, f, http.MethodPost, path, "", `{"password":"wrong password!"}`)
			mu.Lock()
			got[r.status]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if got[http.StatusUnauthorized] != 10 || got[http.StatusTooManyRequests] != 5 {
		t.Fatalf("statuses = %v", got)
	}
}

func TestLockoutSuccessClears(t *testing.T) {
	l := &lockout{fails: map[string]*strike{}}
	now := time.Now()
	for range 9 {
		l.take("k", now)
	}
	l.clear("k")
	for range 9 {
		if l.take("k", now) != 0 {
			t.Fatal("count survived a success")
		}
	}
}

// outputs reports pins 4 and 5 as outputs and 18 as PWM, as a device's state message would.
func outputs(t *testing.T, f *fixture, dev string) {
	t.Helper()
	if err := f.deps.Pins.Report(ctx, f.org, dev, msg.State{Pins: []msg.PinState{
		{P: 4, M: msg.ModeOutput}, {P: 5, M: msg.ModeOutput}, {P: 18, M: msg.ModePWM}}}); err != nil {
		t.Fatal(err)
	}
}

func TestPublicAct(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	outputs(t, f, dev)
	id, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Display: panels.Everyone, Controls: panels.Everyone})
	act := func(wid, body string) reply {
		r, _ := pub(t, f, http.MethodPost, "/api/v1/public/panels/"+tok+"/widgets/"+wid+"/act", "", body)
		return r
	}

	if r := act("s", `{"value":1}`); r.status != http.StatusOK || len(r.body["failed"].([]any)) != 0 {
		t.Fatalf("switch = %d %v", r.status, r.body)
	}
	if r := act("b", `{}`); r.status != http.StatusOK {
		t.Fatalf("button press = %d %v", r.status, r.body)
	}
	if r := act("b", `{"release":true}`); r.status != http.StatusOK {
		t.Fatalf("button release = %d %v", r.status, r.body)
	}
	if r := act("l", `{"value":400}`); r.status != http.StatusOK {
		t.Fatalf("slider = %d %v", r.status, r.body)
	}
	cmds, err := f.deps.Commands.List(ctx, f.org, dev)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, c := range cmds {
		if c.CreatedBy != "panel:"+id+"/public" {
			t.Fatalf("created_by = %q", c.CreatedBy)
		}
		got[c.Name+" "+string(c.Args)] = true
	}
	for _, want := range []string{`pin.write {"p":4,"v":1}`, `pin.write {"p":5,"v":1}`, `pin.write {"p":5,"v":0}`, `pwm.set {"p":18,"duty":400}`} {
		if !got[want] {
			t.Errorf("missing command %s; have %v", want, got)
		}
	}

	for body, wid := range map[string]string{
		`{"value":2}`:                "s",
		`{}`:                         "s",
		`{"value":1}`:                "b",
		`{"value":1001}`:             "l",
		`{"value":5,"release":true}`: "l",
	} {
		if r := act(wid, body); r.status != http.StatusUnprocessableEntity || r.body["code"] != "invalid_value" {
			t.Errorf("%s %s = %d %v", wid, body, r.status, r.body)
		}
	}
	for _, wid := range []string{"v", "t", "c", "nope"} {
		if r := act(wid, `{"value":1}`); r.status != http.StatusNotFound {
			t.Errorf("act on %s = %d", wid, r.status)
		}
	}
}

// A slider always sends pwm.set, so a pin that is only an output is refused.
func TestPublicActSliderNeedsPWM(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	if err := f.deps.Pins.Report(ctx, f.org, dev, msg.State{Pins: []msg.PinState{{P: 18, M: msg.ModeOutput}}}); err != nil {
		t.Fatal(err)
	}
	_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Display: panels.Everyone, Controls: panels.Everyone})
	r, _ := pub(t, f, http.MethodPost, "/api/v1/public/panels/"+tok+"/widgets/l/act", "", `{"value":400}`)
	failed, _ := r.body["failed"].([]any)
	if r.status != http.StatusOK || len(failed) != 1 || failed[0].(map[string]any)["message"] != "pin 18 is not set to pwm" {
		t.Fatalf("slider on output pin = %d %v", r.status, r.body)
	}
	if cmds, _ := f.deps.Commands.List(ctx, f.org, dev); len(cmds) != 0 {
		t.Fatalf("sent %d commands", len(cmds))
	}
}

func TestPublicActRefusals(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	pw := sharePW
	_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Password: &pw, Display: panels.Everyone, Controls: panels.Password})
	path := "/api/v1/public/panels/" + tok + "/widgets/s/act"

	// Locked: the switch is behind the password.
	if r, _ := pub(t, f, http.MethodPost, path, "", `{"value":1}`); r.status != http.StatusNotFound {
		t.Fatalf("locked act = %d", r.status)
	}
	// Unlocked, but pin 4 is not reported as an output: the target fails, nothing is sent.
	cookie := unlock(t, f, tok, sharePW)
	r, _ := pub(t, f, http.MethodPost, path, cookie, `{"value":1}`)
	failed, _ := r.body["failed"].([]any)
	if r.status != http.StatusOK || len(failed) != 1 || failed[0].(map[string]any)["ref"] != "s.0" ||
		failed[0].(map[string]any)["message"] != "pin 4 is not set to output" {
		t.Fatalf("wrong mode = %d %v", r.status, r.body)
	}
	if cmds, _ := f.deps.Commands.List(ctx, f.org, dev); len(cmds) != 0 {
		t.Fatalf("sent %d commands to a pin in the wrong mode", len(cmds))
	}
	// Rate limit per IP: 20 at once (the locked and the wrong-mode acts spent two), then 429.
	for i := 3; i <= 20; i++ {
		if r, _ := pub(t, f, http.MethodPost, path, cookie, `{"value":1}`); r.status != http.StatusOK {
			t.Fatalf("act %d = %d", i, r.status)
		}
	}
	if r, _ := pub(t, f, http.MethodPost, path, cookie, `{"value":1}`); r.status != http.StatusTooManyRequests || r.body["code"] != "rate_limited" {
		t.Fatalf("act 21 = %d %v", r.status, r.body)
	}
}

// One IP spending its budget must not use up the link's shared one for everybody else.
func TestPublicActIPDoesNotDrainLink(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	outputs(t, f, dev)
	_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Display: panels.Everyone, Controls: panels.Everyone})
	rt := chi.NewRouter()
	rt.Method(http.MethodPost, "/api/v1/public/panels/{token}/widgets/{wid}/act",
		actPublicPanel(f.deps, httpserver.NewLimiter(1, 3), httpserver.NewLimiter(1, 2)))
	h := httpserver.WithClientIP(rt)
	do := func(addr string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/public/panels/"+tok+"/widgets/s/act", strings.NewReader(`{"value":1}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	do("192.0.2.1:1")
	do("192.0.2.1:1")
	for i := 0; i < 5; i++ { // refused, and must not touch the link bucket
		if c := do("192.0.2.1:1"); c != http.StatusTooManyRequests {
			t.Fatalf("flooding ip = %d", c)
		}
	}
	if c := do("192.0.2.2:1"); c != http.StatusOK {
		t.Fatalf("other ip = %d, want 200", c)
	}
}

// auditKinds returns the org's security events of one kind, newest first.
func auditKinds(t *testing.T, f *fixture, kind string) []audit.Event {
	t.Helper()
	all, err := f.events.List(ctx, f.org, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	var out []audit.Event
	for _, e := range all {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func TestPublicActAudited(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	outputs(t, f, dev)
	id, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Display: panels.Everyone, Controls: panels.Everyone})
	if r, _ := pub(t, f, http.MethodPost, "/api/v1/public/panels/"+tok+"/widgets/s/act", "", `{"value":1}`); r.status != http.StatusOK {
		t.Fatalf("act = %d %v", r.status, r.body)
	}
	evs := auditKinds(t, f, audit.PanelPublicAct)
	if len(evs) != 1 || evs[0].ActorID != "panel:"+id+"/public" || evs[0].SubjectID != id {
		t.Fatalf("panel_public_act = %+v", evs)
	}
}

// A param act's loop_param_set row names the link, not nobody.
func TestPublicActParamAuditActor(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	g, err := loops.ParseGraph([]byte(`{"nodes":[
		{"id":"door","type":"DIN","params":{"pin":4}},
		{"id":"set","type":"PARAM","params":{"name":"setpoint","default":0,"min":0,"max":1}},
		{"id":"hot","type":"GT"},
		{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":0}}],
		"wires":[{"from":"door","to":"hot","port":0},{"from":"set","to":"hot","port":1},{"from":"hot","to":"lamp","port":0}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.deps.Loops.Save(ctx, f.org, dev, g, "user:t"); err != nil {
		t.Fatal(err)
	}
	doc := panels.Doc{Widgets: []panels.Widget{{ID: "p", Type: "slider", Title: "Setpoint", Layout: panels.Layout{W: 4, H: 2},
		Targets: []panels.Target{{Device: dev, Param: "setpoint"}}}}}
	id, tok := sharedPanel(t, f, doc, panels.SharingInput{Display: panels.Everyone, Controls: panels.Everyone})
	if r, _ := pub(t, f, http.MethodPost, "/api/v1/public/panels/"+tok+"/widgets/p/act", "", `{"value":1}`); r.status != http.StatusOK || len(r.body["failed"].([]any)) != 0 {
		t.Fatalf("act = %d %v", r.status, r.body)
	}
	evs := auditKinds(t, f, audit.LoopParamSet)
	if len(evs) != 1 || evs[0].ActorID != "panel:"+id+"/public" {
		t.Fatalf("loop_param_set = %+v", evs)
	}
}

// On a loop build, a control on a pin the loop reads presses it (loop.force); other pins are written.
func TestPublicActPressesLoopInput(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	g, err := loops.ParseGraph([]byte(loopGraph)) // DIN 4 drives DOUT 2
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.deps.Loops.Save(ctx, f.org, dev, g, "user:t"); err != nil {
		t.Fatal(err)
	}
	if err := f.deps.Devices.MarkOnline(ctx, f.org, dev, "1.0.0", 1, []string{"ota", "telem", "loop"}); err != nil {
		t.Fatal(err)
	}
	outputs(t, f, dev)
	_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Display: panels.Everyone, Controls: panels.Everyone})
	act := func(wid, body string) reply {
		r, _ := pub(t, f, http.MethodPost, "/api/v1/public/panels/"+tok+"/widgets/"+wid+"/act", "", body)
		return r
	}
	if r := act("s", `{"value":1}`); r.status != http.StatusOK || len(r.body["failed"].([]any)) != 0 {
		t.Fatalf("switch on loop input = %d %v", r.status, r.body)
	}
	if r := act("s", `{"value":0}`); r.status != http.StatusOK || len(r.body["failed"].([]any)) != 0 {
		t.Fatalf("switch off = %d %v", r.status, r.body)
	}
	cmds, err := f.deps.Commands.List(ctx, f.org, dev)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range cmds {
		if c.Name == "loop.force" {
			got = append(got, strings.ReplaceAll(string(c.Args), " ", ""))
		}
	}
	if len(got) != 2 {
		t.Fatalf("loop.force commands = %q", got)
	}
	if evs := auditKinds(t, f, audit.LoopInputForced); len(evs) != 2 {
		t.Fatalf("loop_input_forced = %+v", evs)
	}
	// Pin 5 is not a loop input: the button falls through to pin.write, which a loop build refuses.
	if r := act("b", `{}`); r.status != http.StatusOK || len(r.body["failed"].([]any)) != 1 {
		t.Fatalf("button on a non-input pin = %d %v", r.status, r.body)
	}
}

// The page and unlock share the per-IP read budget with live and series.
func TestPublicPageRateLimited(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Display: panels.Everyone, Controls: panels.Hidden})
	for i := 0; i < panels.MaxWidgets; i++ {
		if r, _ := pub(t, f, http.MethodGet, "/api/v1/public/panels/"+tok, "", ""); r.status != http.StatusOK {
			t.Fatalf("get %d = %d", i+1, r.status)
		}
	}
	if r, _ := pub(t, f, http.MethodGet, "/api/v1/public/panels/"+tok, "", ""); r.status != http.StatusTooManyRequests || r.body["code"] != "rate_limited" {
		t.Fatalf("get past the burst = %d %v", r.status, r.body)
	}
	if r, _ := pub(t, f, http.MethodPost, "/api/v1/public/panels/"+tok+"/unlock", "", `{"password":"x"}`); r.status != http.StatusTooManyRequests {
		t.Fatalf("unlock past the burst = %d", r.status)
	}
}

func TestPerformRefusesParamOutsideInt32(t *testing.T) {
	got := perform(ctx, Deps{}, "o", "by", "button", panels.Target{Device: "d", Param: "p"}, send{value: 1 << 40})
	if got != "value is outside the parameter's range" {
		t.Fatalf("perform = %q", got)
	}
}

func dialPublic(t *testing.T, f *fixture, tok, cookie string) *websocket.Conn {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h := http.Header{}
	if cookie != "" {
		h.Set("Cookie", cookie)
	}
	conn, _, err := websocket.Dial(c, "ws"+strings.TrimPrefix(f.srv.URL, "http")+"/api/v1/public/panels/"+tok+"/live", &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

// frameUntil reads frames until ok accepts one; every raw frame is checked for leaked device data.
func frameUntil(t *testing.T, conn *websocket.Conn, dev string, ok func(publicFrame) bool) publicFrame {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, raw, err := conn.Read(c)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if strings.Contains(string(raw), dev) {
			t.Fatalf("frame leaks the device id: %s", raw)
		}
		var fr publicFrame
		if err := json.Unmarshal(raw, &fr); err != nil {
			t.Fatal(err)
		}
		if ok(fr) {
			return fr
		}
	}
}

func TestPublicLive(t *testing.T) {
	old := liveEvery
	liveEvery = 50 * time.Millisecond
	t.Cleanup(func() { liveEvery = old })
	f := testAPI(t)
	dev := f.device(t, "tank")
	outputs(t, f, dev)
	pw := sharePW
	id, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Password: &pw, Display: panels.Everyone, Controls: panels.Password})

	conn := dialPublic(t, f, tok, "")
	first := frameUntil(t, conn, dev, func(publicFrame) bool { return true })
	if _, ok := first.Values["v.0"]; !ok {
		t.Fatalf("snapshot lacks v.0: %+v", first)
	}
	if _, ok := first.Values["s.0"]; ok {
		t.Fatalf("locked switch is streamed: %+v", first)
	}
	if err := f.deps.Telemetry.Ingest(ctx, f.org, dev, time.Now(), msg.Telem{R: []msg.Reading{{K: "adc.34", V: 5}}}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, conn, dev, func(fr publicFrame) bool { v := fr.Values["v.0"]; return v.V != nil && *v.V == 5 })

	// Unlocked, the switch's reported level streams too.
	open := dialPublic(t, f, tok, unlock(t, f, tok, sharePW))
	if err := f.deps.Pins.Report(ctx, f.org, dev, msg.State{Pins: []msg.PinState{{P: 4, M: msg.ModeOutput, V: 1}}}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, open, dev, func(fr publicFrame) bool { v := fr.Values["s.0"]; return v.V != nil && *v.V == 1 })

	// Regenerating the link closes both sockets with 1008 within one tick.
	if _, err := f.deps.Panels.Regenerate(ctx, f.org, id); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*websocket.Conn{conn, open} {
		rc, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var err error
		for err == nil {
			_, _, err = c.Read(rc)
		}
		cancel()
		if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
			t.Fatalf("close = %v, want 1008", err)
		}
	}
}

// ipServer serves the public read handlers with the client IP taken from the X-Test-IP header.
func ipServer(t *testing.T, f *fixture, reads *httpserver.Limiter) *httptest.Server {
	t.Helper()
	rt := chi.NewRouter()
	rt.Method(http.MethodGet, "/live/{token}", livePublicPanel(f.deps, reads, &connCap{}))
	rt.Method(http.MethodGet, "/series/{token}/{wid}", seriesPublicPanel(f.deps, reads))
	h := httpserver.WithClientIP(rt)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = r.Header.Get("X-Test-IP") + ":1"
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestPublicSeriesRateLimited(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Display: panels.Everyone, Controls: panels.Hidden})
	s := ipServer(t, f, httpserver.NewLimiter(1, 2))
	get := func(ip string) int {
		req, _ := http.NewRequest(http.MethodGet, s.URL+"/series/"+tok+"/c", nil)
		req.Header.Set("X-Test-IP", ip)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	get("192.0.2.1")
	get("192.0.2.1")
	if c := get("192.0.2.1"); c != http.StatusTooManyRequests {
		t.Fatalf("third = %d, want 429", c)
	}
	if c := get("192.0.2.2"); c != http.StatusOK {
		t.Fatalf("other ip = %d, want 200", c)
	}
}

func TestPublicLiveCapPerIP(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Display: panels.Everyone, Controls: panels.Hidden})
	s := ipServer(t, f, httpserver.NewLimiter(60, 20))
	dial := func(ip string) (*websocket.Conn, *http.Response, error) {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return websocket.Dial(c, "ws"+strings.TrimPrefix(s.URL, "http")+"/live/"+tok,
			&websocket.DialOptions{HTTPHeader: http.Header{"X-Test-Ip": {ip}}})
	}
	for i := 0; i < maxLivePerIP; i++ {
		conn, _, err := dial("192.0.2.1")
		if err != nil {
			t.Fatalf("socket %d: %v", i, err)
		}
		t.Cleanup(func() { conn.CloseNow() })
	}
	if _, res, err := dial("192.0.2.1"); err == nil || res == nil || res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("6th socket: res=%v err=%v, want 429", res, err)
	}
	conn, _, err := dial("192.0.2.2")
	if err != nil {
		t.Fatalf("other ip: %v", err)
	}
	conn.CloseNow()
}

func TestPublicSeries(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tank")
	if err := f.deps.Telemetry.Ingest(ctx, f.org, dev, time.Now().Add(-time.Minute), msg.Telem{R: []msg.Reading{{K: "adc.34", V: 7}}}); err != nil {
		t.Fatal(err)
	}
	pw := sharePW
	_, tok := sharedPanel(t, f, publicDoc(dev), panels.SharingInput{Password: &pw, Display: panels.Everyone, Controls: panels.Password})
	base := "/api/v1/public/panels/" + tok + "/widgets/"

	r, raw := pub(t, f, http.MethodGet, base+"c/series", "", "")
	series, _ := r.body["series"].([]any)
	if r.status != http.StatusOK || len(series) != 1 || strings.Contains(raw, dev) {
		t.Fatalf("series = %d %s", r.status, raw)
	}
	s := series[0].(map[string]any)
	if s["ref"] != "c.0" || len(s["points"].([]any)) != 1 {
		t.Fatalf("series[0] = %v", s)
	}
	for _, wid := range []string{"v", "s", "nope"} {
		if r, _ := pub(t, f, http.MethodGet, base+wid+"/series", "", ""); r.status != http.StatusNotFound {
			t.Errorf("series of %s = %d", wid, r.status)
		}
	}
}
