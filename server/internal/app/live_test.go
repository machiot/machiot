package app

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	paho "github.com/eclipse/paho.mqtt.golang"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport/mqtt"
)

// dialLive opens tn's owner's live socket by cookie or by token.
func dialLive(t *testing.T, srvURL string, tn *tenant, auth string) *websocket.Conn {
	t.Helper()
	return dialLiveQuery(t, srvURL, tn, auth, "")
}

// dialLiveQuery is dialLive with query appended to the live URL, such as
// "?device=<id>" to follow a device.
func dialLiveQuery(t *testing.T, srvURL string, tn *tenant, auth, query string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	o := &websocket.DialOptions{HTTPClient: tn.client}
	if auth == "token" {
		o = &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {tn.bearer}}}
	}
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srvURL, "http")+"/api/v1/live"+query, o)
	if err != nil {
		t.Fatalf("live socket by %s: %v", auth, err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

// readEvent reads the next event, or fails after 5 s.
func readEvent(t *testing.T, c *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var e map[string]any
	if err := wsjson.Read(ctx, c, &e); err != nil {
		t.Fatalf("read event: %v", err)
	}
	return e
}

// TestLiveEvents follows a device through the real server: a command sent
// over REST, the device coming online over MQTT and going away again.
func TestLiveEvents(t *testing.T) {
	ia := startIsolation(t)
	a := ia.a
	c := dialLive(t, ia.srv.URL, a, "cookie")

	if st, body := ia.send(t, a, "cookie", "POST", "/api/v1/devices/"+a.device+"/commands", `{"name":"ping"}`); st != http.StatusCreated {
		t.Fatalf("send command: %d %s", st, body)
	}
	if e := readEvent(t, c); e["type"] != "command" || e["device_id"] != a.device || e["data"].(map[string]any)["status"] != "pending" {
		t.Fatalf("after POST command: %v", e)
	}

	dev := paho.NewClient(paho.NewClientOptions().AddBroker("tcp://" + ia.cfg.Transport.MQTT.PlainAddr).
		SetClientID(a.device).SetUsername(a.device).SetPassword(a.deviceSecret).
		SetKeepAlive(30 * time.Second).SetAutoReconnect(false))
	wait(t, "connect", dev.Connect())
	e, err := msg.WithBody(msg.Envelope{V: msg.Version, ID: ulid.Make().String(), T: msg.TypeHello, TS: time.Now().Unix(), Seq: 1},
		msg.Hello{FW: "1.0.0", Proto: 1, Board: "esp32-devkit", Caps: []string{"gpio"}, Metrics: []string{}, Max: 4096, Reset: "power_on"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := msg.JSONCodec{MaxBytes: 4096}.Encode(e)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, "hello", dev.Publish(mqtt.UpTopic(a.device, msg.TypeHello), 1, false, b))
	if e := readEvent(t, c); e["type"] != "presence" || e["data"].(map[string]any)["online"] != true {
		t.Fatalf("after hello: %v", e)
	}

	dev.Disconnect(100)
	if e := readEvent(t, c); e["type"] != "presence" || e["data"].(map[string]any)["online"] != false {
		t.Fatalf("after disconnect: %v", e)
	}
}

// TestLiveRefusesForeignOrigin: a cookie-authenticated upgrade from another
// site is refused with 403, while the same cookie from the server's own
// origin is accepted (the positive control).
func TestLiveRefusesForeignOrigin(t *testing.T) {
	ia := startIsolation(t)
	url := "ws" + strings.TrimPrefix(ia.srv.URL, "http") + "/api/v1/live"

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPClient: ia.a.client,
		HTTPHeader: http.Header{"Origin": {"https://evil.example"}},
	})
	if err == nil {
		c.CloseNow()
		t.Fatal("cookie upgrade from https://evil.example succeeded")
	}
	if res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin: %v, want HTTP 403", err)
	}

	own, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPClient: ia.a.client,
		HTTPHeader: http.Header{"Origin": {ia.srv.URL}},
	})
	if err != nil {
		t.Fatalf("same-origin cookie upgrade: %v", err)
	}
	own.CloseNow()
}
