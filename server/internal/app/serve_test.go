package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	paho "github.com/eclipse/paho.mqtt.golang"
	"github.com/jackc/pgx/v5"
	"github.com/oklog/ulid/v2"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/sim"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
	"github.com/machiot/machiot/server/internal/transport/mqtt"
)

// freeAddr returns a 127.0.0.1 address that was free a moment ago.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// serveConfig is a dev-mode config on a fresh database with a plaintext
// MQTT listener on a free port.
func serveConfig(t *testing.T) config.Config {
	t.Helper()
	return config.Config{
		Server: config.Server{Addr: "127.0.0.1:0", PublicURL: "http://localhost:8443", DevMode: true, ShutdownTimeout: 5 * time.Second},
		DB:     config.DB{URL: storetest.URL(t), MaxConns: 5, AutoMigrate: true},
		Transport: config.Transport{
			MQTT:     config.MQTT{Enabled: true, Addr: ":8883", PlainAddr: freeAddr(t), KeepaliveMax: 120 * time.Second},
			WS:       config.Toggle{Enabled: true},
			HTTPPoll: config.HTTPPoll{Enabled: true, MaxWait: 60 * time.Second, MaxBatch: 16},
		},
		Devices:   config.Devices{ProvisioningTokenTTL: time.Hour, OfflineAfter: 90 * time.Second},
		Commands:  config.Commands{DefaultTTL: 30 * time.Second, MaxTTL: 24 * time.Hour},
		Telemetry: config.Telemetry{Retention: 90 * 24 * time.Hour, MaxKeysPerDevice: 256},
		Limits:    config.Limits{DeviceMsgsPerSec: 20, DeviceBurst: 40, MaxEnvelopeBytes: 4096, LoginAttemptsPerMin: 10, APIRequestsPerMin: 600},
		Log:       config.Log{Level: "error", Format: "text"},
	}
}

func wait(t *testing.T, what string, tk paho.Token) {
	t.Helper()
	if !tk.WaitTimeout(5*time.Second) || tk.Error() != nil {
		t.Fatalf("%s: %v", what, tk.Error())
	}
}

func TestServeAnswersHelloOverMQTT(t *testing.T) {
	cfg := serveConfig(t)
	var devs *devices.Service
	var org orgs.Default
	app := fxtest.New(t, Options(cfg), fx.Populate(&devs, &org))
	app.RequireStart()
	defer app.RequireStop()

	ctx := context.Background()
	tok, err := devs.CreateToken(ctx, org.ID, "esp32-devkit", "lab-1")
	if err != nil {
		t.Fatal(err)
	}
	p, err := devs.Provision(ctx, tok.Value, "esp32-devkit", "1.2.0")
	if err != nil {
		t.Fatal(err)
	}

	c := paho.NewClient(paho.NewClientOptions().
		AddBroker("tcp://" + cfg.Transport.MQTT.PlainAddr).
		SetClientID(p.DeviceID).SetUsername(p.DeviceID).SetPassword(p.Secret).
		SetKeepAlive(30 * time.Second).SetAutoReconnect(false))
	wait(t, "connect", c.Connect())
	defer c.Disconnect(100)

	codec := msg.JSONCodec{MaxBytes: cfg.Limits.MaxEnvelopeBytes}
	got := make(chan msg.Envelope, 1)
	wait(t, "subscribe", c.Subscribe(mqtt.DownTopic(p.DeviceID), 1, func(_ paho.Client, m paho.Message) {
		if e, err := codec.Decode(m.Payload()); err == nil {
			select {
			case got <- e:
			default:
			}
		}
	}))

	e, err := msg.WithBody(msg.Envelope{V: msg.Version, ID: ulid.Make().String(), T: msg.TypeHello, TS: time.Now().Unix(), Seq: 1},
		msg.Hello{FW: "1.2.0", Proto: 1, Board: "esp32-devkit", Caps: []string{"gpio"}, Metrics: []string{}, Max: 4096, Reset: "power_on"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := codec.Encode(e)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, "publish hello", c.Publish(mqtt.UpTopic(p.DeviceID, msg.TypeHello), 1, false, b))

	select {
	case r := <-got:
		reply, err := msg.Body[msg.HelloReply](r)
		if r.T != msg.TypeHello || r.Seq != 1 || err != nil || reply.Proto != 1 || reply.Time == 0 {
			t.Fatalf("reply = %+v (%+v, %v), want hello seq 1 with proto 1 and the server time", r, reply, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no hello reply within 5 s")
	}
}

func TestServeAnswersHelloOverWS(t *testing.T) {
	ia := startIsolation(t)
	a := ia.a
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ia.srv.URL, "http")+"/v1/device/ws",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Device " + a.device + ":" + a.deviceSecret}}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()

	b, err := msg.JSONCodec{MaxBytes: 4096}.Encode(helloEnvelope(t, 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
	_, reply, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := msg.JSONCodec{MaxBytes: 4096}.Decode(reply)
	if err != nil || got.T != msg.TypeHello || got.Seq != 1 {
		t.Fatalf("first downlink = %+v (%v), want the hello reply", got, err)
	}
	var online bool
	if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT online FROM devices WHERE id = $1`, a.device).Scan(&online)
	}); err != nil || !online {
		t.Fatalf("online = %v (%v) after hello over WS", online, err)
	}
}

// devicePost sends envelopes to POST /v1/device/messages as id:secret.
func devicePost(t *testing.T, base, id, secret string, es ...msg.Envelope) (int, []byte) {
	t.Helper()
	parts := make([]json.RawMessage, len(es))
	for i, e := range es {
		b, err := msg.JSONCodec{MaxBytes: 4096}.Encode(e)
		if err != nil {
			t.Fatal(err)
		}
		parts[i] = b
	}
	body, _ := json.Marshal(parts)
	return deviceDo(t, "POST", base+"/v1/device/messages", id, secret, body)
}

func deviceDo(t *testing.T, method, url, id, secret string, body []byte) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, url, bytes.NewReader(body))
	req.Header.Set("Authorization", "Device "+id+":"+secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func helloEnvelope(t *testing.T, seq uint64) msg.Envelope {
	t.Helper()
	e, err := msg.WithBody(msg.Envelope{V: msg.Version, ID: ulid.Make().String(), T: msg.TypeHello, TS: time.Now().Unix(), Seq: seq},
		msg.Hello{FW: "1.0.0", Proto: 1, Board: "esp32-devkit", Caps: []string{"gpio"}, Metrics: []string{}, Max: 4096, Reset: "power_on"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestServeAnswersHelloOverHTTP(t *testing.T) {
	ia := startIsolation(t)
	a := ia.a
	st, b := devicePost(t, ia.srv.URL, a.device, a.deviceSecret, helloEnvelope(t, 1))
	var down []json.RawMessage
	if st != http.StatusOK || json.Unmarshal(b, &down) != nil || len(down) == 0 {
		t.Fatalf("POST hello: %d %s", st, b)
	}
	got, err := msg.JSONCodec{MaxBytes: 4096}.Decode(down[0])
	if err != nil || got.T != msg.TypeHello || got.Seq != 1 {
		t.Fatalf("first downlink = %+v (%v), want the hello reply", got, err)
	}
	var online bool
	ctx := context.Background()
	if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT online FROM devices WHERE id = $1`, a.device).Scan(&online)
	}); err != nil || !online {
		t.Fatalf("online = %v (%v) after hello over HTTP", online, err)
	}
	if st, b := deviceDo(t, "GET", ia.srv.URL+"/v1/device/commands?wait=0", a.device, a.deviceSecret, nil); st != http.StatusOK {
		t.Fatalf("poll: %d %s", st, b)
	}
}

// TestSimOverWS: machiotsim's device logic on the WebSocket link follows a pin
// command sent over REST.
func TestSimOverWS(t *testing.T) {
	ia := startIsolation(t)
	a := ia.a
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	s, err := sim.Start(sim.Options{URL: "ws" + strings.TrimPrefix(ia.srv.URL, "http") + "/v1/device/ws",
		DeviceID: a.device, Secret: a.deviceSecret, Profile: prof, FW: "0.0.0-sim"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	for _, body := range []string{`{"name":"pin.mode","args":{"p":2,"m":"output"}}`, `{"name":"pin.write","args":{"p":2,"v":1}}`} {
		if st, reply := ia.send(t, a, "cookie", "POST", "/api/v1/devices/"+a.device+"/commands", body); st != http.StatusCreated {
			t.Fatalf("%s: %d %s", body, st, reply)
		}
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		for _, ps := range s.Pins() {
			if ps.P == 2 && ps.M == msg.ModeOutput && ps.V == 1 {
				return
			}
		}
	}
	t.Fatalf("simulated pins = %+v, want pin 2 output 1", s.Pins())
}

// TestSimOverHTTP: machiotsim's device logic on the HTTP polling link follows a
// pin command sent over REST.
func TestSimOverHTTP(t *testing.T) {
	ia := startIsolation(t)
	a := ia.a
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	s, err := sim.Start(sim.Options{URL: ia.srv.URL + "/v1/device",
		DeviceID: a.device, Secret: a.deviceSecret, Profile: prof, FW: "0.0.0-sim"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	for _, body := range []string{`{"name":"pin.mode","args":{"p":2,"m":"output"}}`, `{"name":"pin.write","args":{"p":2,"v":1}}`} {
		if st, reply := ia.send(t, a, "cookie", "POST", "/api/v1/devices/"+a.device+"/commands", body); st != http.StatusCreated {
			t.Fatalf("%s: %d %s", body, st, reply)
		}
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		for _, ps := range s.Pins() {
			if ps.P == 2 && ps.M == msg.ModeOutput && ps.V == 1 {
				return
			}
		}
	}
	t.Fatalf("simulated pins = %+v, want pin 2 output 1", s.Pins())
}

func TestServeFailsWithoutAListener(t *testing.T) {
	cfg := serveConfig(t)
	cfg.Server.DevMode = false // outside dev_mode nothing defaults the listener
	cfg.Transport.MQTT.PlainAddr = ""
	a := fx.New(Options(cfg))
	if err := a.Err(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := a.Start(ctx)
	if err == nil {
		_ = a.Stop(ctx)
		t.Fatal("start without an MQTT listener succeeded")
	}
	if !strings.Contains(err.Error(), "no listener") {
		t.Fatalf("start error = %v, want no listener", err)
	}
}

func TestMetricsServed(t *testing.T) {
	addr := freeAddr(t)
	ia := startIsolationWith(t, func(c *config.Config) { c.Metrics = config.Metrics{Enabled: true, Addr: addr} })
	if st, b := devicePost(t, ia.srv.URL, ia.a.device, ia.a.deviceSecret, helloEnvelope(t, 1)); st != http.StatusOK {
		t.Fatalf("hello: %d %s", st, b)
	}
	res, err := http.Get("http://" + addr + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	for _, want := range []string{"machiotd_devices_connected 1", `machiotd_device_messages_total{type="hello"} 1`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("metrics lack %q:\n%s", want, b)
		}
	}
	if strings.Contains(string(b), ia.a.device) || strings.Contains(string(b), ia.a.org) {
		t.Error("metrics name a device or an organisation")
	}
	if st, _ := ia.send(t, ia.a, "token", "GET", "/metrics", ""); st == http.StatusOK {
		t.Error("/metrics is served on the public listener")
	}
}
