package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/users"
)

func dialLive(t *testing.T, f *fixture, bearer, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h := http.Header{}
	if bearer != "" {
		h.Set("Authorization", bearer)
	}
	if origin != "" {
		h.Set("Origin", origin)
	}
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(f.srv.URL, "http")+"/api/v1/live", &websocket.DialOptions{HTTPHeader: h})
}

func TestLiveStreamsOwnOrganisation(t *testing.T) {
	f := testAPI(t)
	c, _, err := dialLive(t, f, f.token(t, users.Viewer, users.ScopeDevicesRead), "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()

	// Subscribed before the upgrade finished, so nothing published now is lost.
	f.deps.Hub.Publish("another-org", live.Event{Type: live.TypePins, DeviceID: "theirs"})
	f.deps.Hub.Publish(f.org, live.Event{Type: live.TypePresence, DeviceID: "ours", Data: live.Presence{Online: true}})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got map[string]any
	if err := wsjson.Read(ctx, c, &got); err != nil {
		t.Fatal(err)
	}
	if got["type"] != "presence" || got["device_id"] != "ours" || got["data"].(map[string]any)["online"] != true {
		t.Fatalf("got %v, want our presence event (and never another organisation's)", got)
	}
}

func TestLiveRefusals(t *testing.T) {
	f := testAPI(t)
	for name, tc := range map[string]struct {
		bearer, origin string
		want           int
	}{
		"no credentials":    {"", "", http.StatusUnauthorized},
		"no devices:read":   {f.token(t, users.Operator, users.ScopeCommandsWrite), "", http.StatusForbidden},
		"cross-site origin": {f.token(t, users.Viewer, users.ScopeDevicesRead), "https://evil.example", http.StatusForbidden},
	} {
		c, res, err := dialLive(t, f, tc.bearer, tc.origin)
		if err == nil {
			c.CloseNow()
			t.Errorf("%s: upgraded, want %d", name, tc.want)
			continue
		}
		if res == nil || res.StatusCode != tc.want {
			t.Errorf("%s: %v, want status %d", name, res, tc.want)
		}
	}
	if r := do(t, f.srv, "GET", "/api/v1/live", f.token(t, users.Viewer, users.ScopeDevicesRead), ""); r.status != http.StatusUpgradeRequired {
		t.Errorf("plain GET: %d, want 426", r.status)
	}
}

func TestLiveFollowDevice(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "followed")
	follow := func(bearer string) (*websocket.Conn, *http.Response, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return websocket.Dial(ctx, "ws"+strings.TrimPrefix(f.srv.URL, "http")+"/api/v1/live?device="+dev,
			&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {bearer}}})
	}
	if _, res, err := follow(f.token(t, users.Viewer, users.ScopeDevicesRead)); err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("without telemetry:read: %v %v, want 403", res, err)
	}
	c, _, err := follow(f.token(t, users.Viewer, users.ScopeDevicesRead, users.ScopeTelemetryRead))
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if err := f.deps.Telemetry.Ingest(ctx, f.org, dev, time.Now(), msg.Telem{R: []msg.Reading{{K: "adc.34", V: 5}}}); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := c.Read(rctx)
	if err != nil {
		t.Fatal(err)
	}
	var e struct {
		Type     string `json:"type"`
		DeviceID string `json:"device_id"`
		Data     struct {
			Values map[string]float64 `json:"values"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &e); err != nil || e.Type != "telemetry" || e.DeviceID != dev || e.Data.Values["adc.34"] != 5 {
		t.Fatalf("event %s: %v", data, err)
	}
}

func TestLiveFollowLimit(t *testing.T) {
	f := testAPI(t)
	tok := f.token(t, users.Viewer, users.ScopeDevicesRead, users.ScopeTelemetryRead)
	q := strings.Repeat("device=x&", 33)
	r := do(t, f.srv, http.MethodGet, "/api/v1/live?"+q, tok, "")
	if r.status != http.StatusBadRequest || r.body["code"] != "too_many_devices" {
		t.Fatalf("33 devices = %d %v", r.status, r.body)
	}
}

// Empty device values follow nothing: they neither count toward the cap nor need telemetry:read.
func TestLiveIgnoresEmptyDevice(t *testing.T) {
	f := testAPI(t)
	tok := f.token(t, users.Viewer, users.ScopeDevicesRead)
	r := do(t, f.srv, http.MethodGet, "/api/v1/live?"+strings.Repeat("device=&", 40), tok, "")
	if r.status != http.StatusUpgradeRequired {
		t.Fatalf("40 empty devices = %d %v, want 426", r.status, r.body)
	}
}

// Shutdown closes the stream with 1001 rather than cutting it.
func TestLiveGoesAwayOnShutdown(t *testing.T) {
	f := testAPI(t)
	c, _, err := dialLive(t, f, f.token(t, users.Viewer, users.ScopeDevicesRead), "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	close(f.deps.Draining)
	rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err = c.Read(rctx)
	if websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("read after shutdown: %v, want close 1001", err)
	}
}

func TestLiveEndsWhenTokenRevoked(t *testing.T) {
	old := liveEvery
	liveEvery = 50 * time.Millisecond
	t.Cleanup(func() { liveEvery = old })

	f := testAPI(t)
	bearer := f.token(t, users.Viewer, users.ScopeDevicesRead)
	c, _, err := dialLive(t, f, bearer, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()

	ctx := context.Background()
	sess, err := f.deps.Users.LookupToken(ctx, strings.TrimPrefix(bearer, "Bearer "))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.deps.Users.RevokeToken(ctx, sess, sess.TokenID); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, _, err = c.Read(rctx)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("read after revoke: %v, want close 1008", err)
	}
}
