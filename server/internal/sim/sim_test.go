package sim

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

func testSim(t *testing.T) *Sim {
	t.Helper()
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	return newSim(Options{DeviceID: "d1", Profile: p, FW: "1.0.0"})
}

func down(t *testing.T, id string, ty msg.Type, body any) msg.Envelope {
	t.Helper()
	e, err := msg.WithBody(msg.Envelope{V: msg.Version, ID: id, T: ty, TS: 1, Seq: 1, Exp: time.Now().Add(time.Hour).Unix()}, body)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func pin(ps []msg.PinState, n int) (msg.PinState, bool) {
	for _, p := range ps {
		if p.P == n {
			return p, true
		}
	}
	return msg.PinState{}, false
}

func TestHello(t *testing.T) {
	h, err := msg.Body[msg.Hello](testSim(t).hello())
	if err != nil || h.Board != "esp32-devkit" || h.FW != "1.0.0" || h.Proto != msg.Version || h.Max != msg.DefaultMaxBytes {
		t.Fatalf("hello = %+v, %v", h, err)
	}
}

// A loop build reports the loop and no pin caps; a direct build reports no loop.
func TestHelloLoopBuild(t *testing.T) {
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../spec/loop/device-loop.json")
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := loopfmt.ParseNodes(raw)
	if err != nil {
		t.Fatal(err)
	}
	loopSim := newSim(Options{DeviceID: "d1", Profile: p, FW: "1.0.0", Loop: nodes})
	loopSim.mu.Lock()
	h, err := msg.Body[msg.Hello](loopSim.hello())
	loopSim.mu.Unlock()
	if err != nil || h.Loop == nil || h.Loop.State != msg.LoopRun {
		t.Fatalf("loop build hello = %+v, %v", h, err)
	}
	for _, c := range []string{"gpio", "adc", "pwm"} {
		if slices.Contains(h.Caps, c) {
			t.Errorf("loop build caps %v include %s", h.Caps, c)
		}
	}
	direct := testSim(t)
	direct.mu.Lock()
	h, err = msg.Body[msg.Hello](direct.hello())
	direct.mu.Unlock()
	if err != nil || h.Loop != nil || slices.Contains(h.Caps, "loop") || !slices.Contains(h.Caps, "gpio") {
		t.Fatalf("direct build hello = %+v, %v", h, err)
	}
}

func TestHelloReplyReportsThenApplies(t *testing.T) {
	s := testSim(t)
	out := s.handle(down(t, "h1", msg.TypeHello, msg.HelloReply{Time: 1, Proto: 1, Desired: msg.Desired{
		Pins: []msg.PinState{{P: 2, M: msg.ModeOutput, V: 1}},
	}}))
	if len(out) != 2 || out[0].T != msg.TypeState || out[1].T != msg.TypeState {
		t.Fatalf("uplinks = %+v, want state, state", out)
	}
	before, _ := msg.Body[msg.State](out[0])
	after, _ := msg.Body[msg.State](out[1])
	if _, ok := pin(before.Pins, 2); ok {
		t.Fatalf("first state already has pin 2: %+v", before)
	}
	if p, ok := pin(after.Pins, 2); !ok || p.M != msg.ModeOutput || p.V != 1 {
		t.Fatalf("second state = %+v, want pin 2 output 1", after)
	}
}

func TestCommandsAreAcked(t *testing.T) {
	s := testSim(t)
	ack := func(e msg.Envelope) msg.Ack {
		t.Helper()
		out := s.handle(e)
		if len(out) != 1 || out[0].T != msg.TypeAck {
			t.Fatalf("uplinks = %+v, want one ack", out)
		}
		a, err := msg.Body[msg.Ack](out[0])
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	mode := down(t, "c1", msg.TypeCmd, msg.Cmd{N: "pin.mode", A: json.RawMessage(`{"p":2,"m":"output"}`)})
	write := down(t, "c2", msg.TypeCmd, msg.Cmd{N: "pin.write", A: json.RawMessage(`{"p":2,"v":1}`)})
	if a := ack(mode); a.Ref != "c1" || a.S != msg.StatusOK {
		t.Fatalf("pin.mode ack = %+v", a)
	}
	if a := ack(write); a.Ref != "c2" || a.S != msg.StatusOK {
		t.Fatalf("pin.write ack = %+v", a)
	}
	if p, _ := pin(s.dev.Pins(), 2); p.V != 1 {
		t.Fatalf("pin 2 = %+v, want 1", p)
	}
	if a := ack(write); a.S != msg.StatusOK { // a redelivery gets the same ack
		t.Fatalf("duplicate ack = %+v", a)
	}
	reserved := down(t, "c3", msg.TypeCmd, msg.Cmd{N: "pin.write", A: json.RawMessage(`{"p":1,"v":1}`)})
	if a := ack(reserved); a.S != msg.StatusRejected || a.R != msg.ReasonReservedPin {
		t.Fatalf("reserved pin ack = %+v", a)
	}
}

func TestOtherDownlinksAreIgnored(t *testing.T) {
	s := testSim(t)
	for _, e := range []msg.Envelope{
		down(t, "a1", msg.TypeAck, msg.Ack{Ref: "h", S: msg.StatusRejected, R: msg.ReasonUnsupportedVersion}),
		down(t, "t1", msg.TypeTelem, msg.Telem{}),
		{V: msg.Version, ID: "x1", T: msg.TypeHello, B: json.RawMessage(`"not a reply"`)},
	} {
		if out := s.handle(e); len(out) != 0 {
			t.Errorf("%s: uplinks = %+v, want none", e.T, out)
		}
	}
}

func TestProvisionAndCreds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]string
		if r.Method != http.MethodPost || r.URL.Path != "/v1/device/provision" || json.NewDecoder(r.Body).Decode(&req) != nil {
			http.NotFound(w, r)
			return
		}
		if req["token"] != "tok" || req["board"] != "esp32-devkit" || req["fw"] != "1.0.0" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"invalid_token","message":"invalid or expired token","details":{}}`))
			return
		}
		_, _ = w.Write([]byte(`{"device_id":"d1","secret":"s3cret","endpoints":{"mqtt":"mqtt://localhost:1883"}}`))
	}))
	defer srv.Close()

	ctx := context.Background()
	c, err := Provision(ctx, srv.URL+"/", "tok", "esp32-devkit", "1.0.0")
	want := Creds{DeviceID: "d1", Secret: "s3cret", Board: "esp32-devkit", Endpoints: map[string]string{"mqtt": "mqtt://localhost:1883"}}
	if err != nil || !reflect.DeepEqual(c, want) {
		t.Fatalf("Provision = %+v, %v", c, err)
	}
	if _, err := Provision(ctx, srv.URL, "bad", "esp32-devkit", "1.0.0"); err == nil || !strings.Contains(err.Error(), "invalid_token") {
		t.Fatalf("bad token: %v", err)
	}

	path := filepath.Join(t.TempDir(), "machiotsim.json")
	if _, err := LoadCreds(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	if err := SaveCreds(path, c); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadCreds(path); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("LoadCreds = %+v, %v", got, err)
	}
}

// TestI2CChips: a board with the i2c cap carries an SSD1306 at 0x3C and a
// BME280 at 0x76 once its bus is on, and keeps them across the reconnect a
// bus change forces (16c2, reason resync) and across an OTA reset.
func TestI2CChips(t *testing.T) {
	s := testSim(t)
	n := 0
	ack := func(name, args string) msg.Ack {
		t.Helper()
		n++
		out := s.handle(down(t, "c"+string(rune('a'+n)), msg.TypeCmd, msg.Cmd{N: name, A: json.RawMessage(args)}))
		if len(out) != 1 || out[0].T != msg.TypeAck {
			t.Fatalf("%s: uplinks = %+v, want one ack", name, out)
		}
		a, err := msg.Body[msg.Ack](out[0])
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	busOn := func(id string) {
		t.Helper()
		s.handle(down(t, id, msg.TypeHello, msg.HelloReply{Time: 1, Proto: 1, Desired: msg.Desired{
			I2C: &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000},
		}}))
	}
	check := func(when string) {
		t.Helper()
		if a := ack("i2c.scan", `{}`); a.S != msg.StatusOK || string(a.D) != `{"found":[60,118]}` {
			t.Fatalf("%s: scan ack = %+v (d %s), want found [60,118]", when, a, a.D)
		}
		if a := ack("i2c.xfer", `{"a":118,"ops":[{"w":"D0"},{"r":1}]}`); a.S != msg.StatusOK || string(a.D) != `{"r":["60"]}` {
			t.Fatalf("%s: chip-ID ack = %+v (d %s), want r [\"60\"]", when, a, a.D)
		}
	}

	if a := ack("i2c.scan", `{}`); a.S != msg.StatusRejected || a.R != msg.ReasonUnsupported {
		t.Fatalf("scan with the bus off = %+v, want rejected unsupported", a)
	}
	busOn("h1")
	check("first connection")
	busOn("h2") // the resync reconnect: a new connection, a new hello reply
	check("after resync")
	s.dev = newDevice(s.o) // what an OTA reset does
	busOn("h3")
	check("after OTA reset")

	p := s.o.Profile
	p.Caps, p.I2C = []string{"gpio"}, nil
	d := newDevice(Options{Profile: p})
	d.Apply(msg.Desired{I2C: &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}})
	if b := d.I2C(); b == nil || b.Err != msg.ReasonUnsupported {
		t.Fatalf("bus on a board without i2c = %+v, want err unsupported", b)
	}
}
