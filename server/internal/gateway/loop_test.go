package gateway

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

// loopGolden drives DOUT 2 from DIN 4 (compiled source).
const loopGolden = `{"nodes":[
	{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":1}},
	{"id":"door","type":"DIN","params":{"pin":4}}],
	"wires":[{"from":"door","to":"lamp","port":0}]}`

// deploy stores raw as the loop of device dev.
func (f *fixture) deploy(t *testing.T, dev, raw string) loops.Loop {
	t.Helper()
	g, err := loops.ParseGraph([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	l, err := f.loops.Save(ctx, f.dev.OrgID, dev, g, "user:u")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// subscriber provisions a second device whose loop reads pin 4 of f.dev.
func (f *fixture) subscriber(t *testing.T) string {
	t.Helper()
	tok, err := f.devs.CreateToken(ctx, f.dev.OrgID, "esp32-devkit", "sub")
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.devs.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	f.deploy(t, p.DeviceID, fmt.Sprintf(`{"nodes":[
		{"id":"far","type":"REMOTE","params":{"source":{"device":%q,"pin":4}}},
		{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":0}}],
		"wires":[{"from":"far","to":"lamp","port":0}]}`, f.dev.ID))
	return p.DeviceID
}

// loopIns lists dev's loop.in args, newest first.
func (f *fixture) loopIns(t *testing.T, dev string) []string {
	t.Helper()
	list, err := f.cmds.List(ctx, f.dev.OrgID, dev)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range list {
		if c.Name == "loop.in" {
			out = append(out, strings.ReplaceAll(string(c.Args), " ", ""))
		}
	}
	return out
}

func TestEventRelaysAndUnlinks(t *testing.T) {
	f := setup(t, noLimit)
	sub := f.subscriber(t)
	s := f.helloed(t)
	recv(t, f, s, envelope(t, msg.TypeEvent, msg.Event{P: 4, V: 1, K: "change"}))
	if got := f.loopIns(t, sub); len(got) != 1 || !strings.Contains(got[0], `"ok":1`) {
		t.Fatalf("after event: %q", got)
	}
	f.g.Disconnect(s, "lost")
	if got := f.loopIns(t, sub); len(got) != 2 || !strings.Contains(got[0], `"ok":0`) {
		t.Fatalf("after disconnect: %q", got)
	}
}

func TestLoopEventIsNotPinZero(t *testing.T) {
	f := setup(t, noLimit)
	f.loops.Alerts = alerts.NewService(f.pool)
	s := f.helloed(t)
	n := 1
	recv(t, f, s, envelope(t, msg.TypeEvent, msg.Event{K: "loop", N: &n, V: 9}))                     // firmware before names
	recv(t, f, s, envelope(t, msg.TypeEvent, msg.Event{K: "loop", N: &n, Name: "door_open", V: 1})) // stored under its name
	recv(t, f, s, envelope(t, msg.TypeEvent, msg.Event{K: "loop", N: &n, Name: "sys.heap", V: 2}))  // not a name: loop.1
	recv(t, f, s, envelope(t, msg.TypeEvent, msg.Event{K: "loop_fault", R: "assert"}))
	var pin0 int
	var keys, kinds string
	if err := store.System(ctx, f.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pins WHERE device_id = $1 AND pin = 0`, f.dev.ID).Scan(&pin0); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(string_agg(DISTINCT key, ','), '') FROM telemetry WHERE device_id = $1`, f.dev.ID).Scan(&keys); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT coalesce(string_agg(kind, ','), '') FROM alerts WHERE device_id = $1`, f.dev.ID).Scan(&kinds)
	}); err != nil {
		t.Fatal(err)
	}
	if pin0 != 0 || keys != "door_open,loop.1" || kinds != "loop_fault" {
		t.Fatalf("pin 0 rows %d, telemetry keys %q, alerts %q", pin0, keys, kinds)
	}
}

func TestHelloFillsDesiredLoop(t *testing.T) {
	f := setup(t, noLimit)
	l := f.deploy(t, f.dev.ID, loopGolden)
	if _, err := f.loops.SetRun(ctx, f.dev.OrgID, f.dev.ID, true, "user:u"); err != nil {
		t.Fatal(err)
	}
	s := f.connect(t)
	h := hello(1)
	h.Loop = &msg.LoopHello{ID: l.SourceID, State: msg.LoopRun}
	recv(t, f, s, envelope(t, msg.TypeHello, h))
	r, err := msg.Body[msg.HelloReply](s.take()[0])
	if err != nil || r.Desired.Loop == nil || !r.Desired.Loop.Run {
		t.Fatalf("reply %+v, %v", r, err)
	}
	got, err := f.loops.Get(ctx, f.dev.OrgID, f.dev.ID)
	if err != nil || got.ReportedState != "run" {
		t.Fatalf("reported %+v, %v", got, err)
	}
}

// A source that reconnects refreshes its subscribers without a value change.
func TestReconnectingSourceRefreshesSubscribers(t *testing.T) {
	f := setup(t, noLimit)
	sub := f.subscriber(t)
	s := f.helloed(t)
	recv(t, f, s, envelope(t, msg.TypeEvent, msg.Event{P: 4, V: 1, K: "change"}))
	f.g.Disconnect(s, "lost")
	if got := f.loopIns(t, sub); len(got) != 2 || !strings.Contains(got[0], `"ok":0`) {
		t.Fatalf("after disconnect: %q", got)
	}
	s = f.helloed(t) // pin 4 still holds 1: no event follows, only the state
	recv(t, f, s, envelope(t, msg.TypeState, msg.State{Pins: []msg.PinState{{P: 4, M: msg.ModeInput, V: 1}}}))
	if got := f.loopIns(t, sub); len(got) != 3 || !strings.Contains(got[0], `"v":1`) || !strings.Contains(got[0], `"ok":1`) {
		t.Fatalf("after reconnect: %q", got)
	}
}
