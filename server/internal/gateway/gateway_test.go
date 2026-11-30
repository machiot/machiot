package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/oklog/ulid/v2"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
)

func TestNewerSessionReplacesOlder(t *testing.T) {
	f := setup(t, noLimit)
	if err := f.devs.MarkOnline(ctx, f.dev.OrgID, f.dev.ID, "1.0.0", 1, nil); err != nil {
		t.Fatal(err)
	}
	old := f.connect(t)
	cur := f.connect(t)

	if err := f.g.Receive(ctx, old, envelope(t, msg.TypeState, msg.State{})); !errors.Is(err, errReplaced) {
		t.Fatalf("Receive on a replaced session = %v, want errReplaced", err)
	}
	f.g.Disconnect(old, "lost")
	if !f.online(t) || f.g.current(cur) == nil {
		t.Fatal("a replaced session's Disconnect must not touch the current one")
	}
	f.g.Disconnect(cur, "lost")
	if f.online(t) || f.g.current(cur) != nil {
		t.Fatal("the current session's Disconnect must mark the device offline and forget it")
	}
	f.g.Disconnect(cur, "lost") // a second call is harmless
}

func TestHelloRepliesWithTimeAndDesiredState(t *testing.T) {
	f := setup(t, noLimit)
	f.create(t, "pin.mode", `{"p":4,"m":"output","fs":0}`)
	f.create(t, "pin.write", `{"p":4,"v":1}`)
	want, err := f.pins.Desired(ctx, f.dev.OrgID, f.dev.ID)
	if err != nil || len(want.Pins) != 1 {
		t.Fatalf("fixture desired state = %+v, %v", want, err)
	}
	s := f.connect(t)
	if f.online(t) {
		t.Fatal("Connect alone must not mark the device online")
	}
	recv(t, f, s, envelope(t, msg.TypeHello, hello(1)))

	sent := s.take()
	if len(sent) == 0 || sent[0].T != msg.TypeHello || sent[0].Seq != 1 || sent[0].TS != t0.Unix() || sent[0].V != 1 {
		t.Fatalf("first downlink = %+v, want the hello reply with seq 1", sent)
	}
	r, err := msg.Body[msg.HelloReply](sent[0])
	if err != nil || r.Time != t0.Unix() || r.Proto != 1 {
		t.Fatalf("reply = %+v, %v", r, err)
	}
	got, _ := json.Marshal(r.Desired)
	exp, _ := json.Marshal(want)
	if string(got) != string(exp) {
		t.Fatalf("desired = %s, want %s", got, exp)
	}
	if !f.online(t) {
		t.Fatal("hello must mark the device online")
	}
}

func TestDownlinkRespectsHelloMax(t *testing.T) {
	f := setup(t, noLimit)
	s := f.connect(t)
	h := hello(1)
	h.Max = 512
	recv(t, f, s, envelope(t, msg.TypeHello, h))
	if sent := s.take(); len(sent) != 1 || sent[0].Seq != 1 {
		t.Fatalf("hello reply = %+v", sent)
	}

	big, err := newEnvelope(msg.Version, msg.TypeAck, msg.Ack{Ref: strings.Repeat("x", 600), S: msg.StatusOK})
	if err != nil {
		t.Fatal(err)
	}
	c := f.g.byID(f.dev.ID)
	c.mu.Lock()
	err = f.g.sendLocked(ctx, c, big)
	c.mu.Unlock()
	if !errors.Is(err, errTooBig) {
		t.Fatalf("600-byte downlink to a 512-byte device: %v, want errTooBig", err)
	}
	if sent := s.take(); len(sent) != 0 {
		t.Fatalf("sent %d envelopes, want none", len(sent))
	}

	// A command that fits still goes out, and the refused envelope used no seq.
	cmd := f.create(t, "ping", `{}`)
	f.g.notify(ctx, f.dev.ID)
	if sent := s.take(); len(sent) != 1 || sent[0].ID != cmd.ID || sent[0].Seq != 2 {
		t.Fatalf("downlink = %+v, want the ping with seq 2", sent)
	}
}

func TestUnsupportedVersionIsRejected(t *testing.T) {
	f := setup(t, noLimit)
	for _, proto := range []int{0, msg.Version + 1} {
		s := f.connect(t)
		h := envelope(t, msg.TypeHello, hello(proto))
		if err := f.g.Receive(ctx, s, h); !errors.Is(err, errUnsupportedVersion) {
			t.Fatalf("proto %d: Receive = %v, want errUnsupportedVersion", proto, err)
		}
		sent := s.take()
		if len(sent) != 1 || sent[0].T != msg.TypeAck {
			t.Fatalf("proto %d: downlink = %+v, want one ack", proto, sent)
		}
		a, err := msg.Body[msg.Ack](sent[0])
		if err != nil || a.Ref != h.ID || a.S != msg.StatusRejected || a.R != msg.ReasonUnsupportedVersion {
			t.Fatalf("proto %d: ack = %+v, %v", proto, a, err)
		}
	}
	if f.online(t) {
		t.Fatal("a rejected hello must not mark the device online")
	}
}

func TestMessagesBeforeHelloCloseTheSession(t *testing.T) {
	f := setup(t, noLimit)
	s := f.connect(t)
	if err := f.g.Receive(ctx, s, envelope(t, msg.TypeState, msg.State{})); !errors.Is(err, errNoHello) {
		t.Fatalf("state before hello = %v, want errNoHello", err)
	}
}

func TestHelloAfterRevocationFails(t *testing.T) {
	f := setup(t, noLimit)
	s := f.connect(t)
	if err := f.devs.Revoke(ctx, f.dev.OrgID, f.dev.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.g.Receive(ctx, s, envelope(t, msg.TypeHello, hello(1))); !errors.Is(err, devices.ErrNotFound) {
		t.Fatalf("hello of a revoked device = %v, want devices.ErrNotFound", err)
	}
	if len(s.take()) != 0 || f.online(t) {
		t.Fatal("a revoked device must get no reply and stay offline")
	}
}

func TestRateLimitDropsExcessMessages(t *testing.T) {
	f := setup(t, config.Limits{DeviceMsgsPerSec: 1, DeviceBurst: 2})
	s := f.connect(t)
	for range 3 {
		recv(t, f, s, envelope(t, msg.TypeHello, hello(1))) // the third is dropped, not an error
	}
	if n := len(s.take()); n != 2 {
		t.Fatalf("%d replies within the burst, want 2", n)
	}
	f.clk.add(time.Second)
	recv(t, f, s, envelope(t, msg.TypeHello, hello(1)))
	if n := len(s.take()); n != 1 {
		t.Fatalf("%d replies after one second at 1/s, want 1", n)
	}
}

func TestStateEventAndAckReachTheServices(t *testing.T) {
	f := setup(t, noLimit)
	cmd := f.create(t, "pin.mode", `{"p":4,"m":"output"}`)
	s := f.helloed(t)
	recv(t, f, s, envelope(t, msg.TypeState, msg.State{Pins: []msg.PinState{{P: 4, M: msg.ModeOutput, V: 0}}}))
	recv(t, f, s, envelope(t, msg.TypeEvent, msg.Event{P: 4, V: 1, K: "change"}))
	if m, v := f.reported(t, 4); m != msg.ModeOutput || v == nil || *v != 1 {
		t.Fatalf("reported pin 4 = %q, %v; want output, 1", m, v)
	}

	ack := msg.Ack{Ref: cmd.ID, S: msg.StatusOK}
	recv(t, f, s, envelope(t, msg.TypeAck, ack))
	recv(t, f, s, envelope(t, msg.TypeAck, ack)) // duplicate ack: dropped quietly
	got, err := f.cmds.Get(ctx, f.dev.OrgID, cmd.ID)
	if err != nil || got.Status != msg.StatusOK {
		t.Fatalf("command = %+v, %v; want ok", got, err)
	}
}

func TestReplayedEnvelopeIsIgnored(t *testing.T) {
	f := setup(t, noLimit)
	s := f.helloed(t)
	on := envelope(t, msg.TypeEvent, msg.Event{P: 4, V: 1, K: "change"})
	recv(t, f, s, on)
	recv(t, f, s, envelope(t, msg.TypeEvent, msg.Event{P: 4, V: 0, K: "change"}))
	recv(t, f, s, on)
	if _, v := f.reported(t, 4); v == nil || *v != 0 {
		t.Fatalf("reported value = %v, want 0 (the replay must be ignored)", v)
	}
}

func TestBadAndUnknownMessagesAreDropped(t *testing.T) {
	f := setup(t, noLimit)
	cmd := f.create(t, "pin.mode", `{"p":4,"m":"output"}`)
	s := f.helloed(t)
	before, err := f.cmds.Get(ctx, f.dev.OrgID, cmd.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []msg.Envelope{
		envelope(t, msg.TypeAck, msg.Ack{Ref: ulid.Make().String(), S: msg.StatusOK}),                    // unknown command
		envelope(t, msg.TypeAck, msg.Ack{Ref: cmd.ID, S: "maybe"}),                                       // invalid status
		envelope(t, msg.TypeState, json.RawMessage(`{"pins":"x","config":{}}`)),                          // malformed body
		envelope(t, msg.TypeState, json.RawMessage(`{"pins":[{"p":4,"m":"bogus","v":1}],"config":{}}`)),  // unknown mode
		envelope(t, msg.TypeState, json.RawMessage(`{"pins":[{"P":4,"M":"output","v":1}],"config":{}}`)), // keys differ in case
		envelope(t, msg.TypeTelem, msg.Telem{R: []msg.Reading{{K: "rssi", V: -60}}}),
		envelope(t, "zzz", struct{}{}), // unknown type
	} {
		recv(t, f, s, e)
	}
	if n := len(s.take()); n != 0 {
		t.Fatalf("%d downlink envelopes after dropped messages, want 0", n)
	}
	if m, v := f.reported(t, 4); m != "" || v != nil {
		t.Fatalf("pin 4 reported %q, %v after dropped messages, want nothing", m, v)
	}
	after, err := f.cmds.Get(ctx, f.dev.OrgID, cmd.ID)
	if err != nil || after.Status != before.Status {
		t.Fatalf("command status = %q, %v; want unchanged %q", after.Status, err, before.Status)
	}
}

func TestTelemStored(t *testing.T) {
	f := setup(t, noLimit)
	s := f.helloed(t)
	recv(t, f, s, envelope(t, msg.TypeTelem, msg.Telem{R: []msg.Reading{{K: "adc.34", V: 2048}}, H: map[string]float64{"rssi": -61}}))
	if n := f.telemetryRows(t); n != 2 {
		t.Fatalf("stored %d values, want 2", n)
	}
}

func TestTelemReservedKeyDropped(t *testing.T) {
	f := setup(t, noLimit)
	s := f.helloed(t)
	// Dropped, not fatal: Receive returns nil and the session stays up.
	recv(t, f, s, envelope(t, msg.TypeTelem, msg.Telem{R: []msg.Reading{{K: "sys.rssi", V: 1}}}))
	if n := f.telemetryRows(t); n != 0 {
		t.Fatalf("stored %d values, want 0", n)
	}
	if got := s.closedWith(); got != "" {
		t.Fatalf("session closed with %q", got)
	}
}

func TestEventsAndAdcReadingsFeedCharts(t *testing.T) {
	f := setup(t, noLimit)
	s := f.helloed(t)
	recv(t, f, s, envelope(t, msg.TypeEvent, msg.Event{P: 4, V: 1, K: "change"}))
	recv(t, f, s, envelope(t, msg.TypeEvent, msg.Event{P: 34, V: 2100, K: "threshold"}))
	if v := f.telemetryValue(t, "pin.4"); v != 1 {
		t.Fatalf("pin.4 = %v, want 1", v)
	}
	if v := f.telemetryValue(t, "pin.34"); v != 2100 {
		t.Fatalf("pin.34 = %v, want 2100", v)
	}
	recv(t, f, s, envelope(t, msg.TypeTelem, msg.Telem{R: []msg.Reading{{K: "adc.34", V: 1234}, {K: "temp", V: 21.5}}}))
	if _, v := f.reported(t, 34); v == nil || *v != 1234 {
		t.Fatalf("reported pin 34 = %v, want 1234 from adc.34", v)
	}
	if v := f.telemetryValue(t, "adc.34"); v != 1234 {
		t.Fatalf("adc.34 = %v, want 1234", v)
	}
}

func TestTelemOutOfRangeAdcReadingNotReported(t *testing.T) {
	f := setup(t, noLimit)
	s := f.helloed(t)
	// Stored as telemetry, but not reported as a pin value; the session stays up.
	recv(t, f, s, envelope(t, msg.TypeTelem, msg.Telem{R: []msg.Reading{{K: "adc.34", V: 5e9}, {K: "adc.35", V: 1.5}, {K: "adc.034", V: 7}}}))
	ps, err := f.pins.List(ctx, f.dev.OrgID, f.dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if (p.Pin == 34 || p.Pin == 35) && p.ReportedValue != nil {
			t.Fatalf("reported pin %d = %d, want none", p.Pin, *p.ReportedValue)
		}
	}
	if got := s.closedWith(); got != "" {
		t.Fatalf("session closed with %q", got)
	}
}

func TestHelloSendsDueCommandsAfterTheReply(t *testing.T) {
	f := setup(t, noLimit)
	a := f.create(t, "ping", `{}`)
	b := f.create(t, "pin.mode", `{"p":4,"m":"output"}`)
	s := f.connect(t)
	recv(t, f, s, envelope(t, msg.TypeHello, hello(1)))
	sent := s.take()
	if len(sent) != 3 || sent[0].T != msg.TypeHello {
		t.Fatalf("downlink = %+v, want the reply and two commands", sent)
	}
	for i, c := range []commands.Command{a, b} {
		e := sent[i+1]
		if e.T != msg.TypeCmd || e.ID != c.ID || e.Seq != uint64(i+2) || e.TS != t0.Unix() || e.Exp != c.Exp.Unix() {
			t.Fatalf("downlink %d = %+v, want command %s with seq %d", i+1, e, c.ID, i+2)
		}
	}
}

func TestNotifyWaitsForHelloAndSendsOnlyDueCommands(t *testing.T) {
	f := setup(t, noLimit)
	s := f.connect(t)
	first := f.create(t, "ping", `{}`)
	f.g.notify(ctx, f.dev.ID)
	if n := len(s.take()); n != 0 {
		t.Fatalf("%d envelopes sent before the hello", n)
	}
	recv(t, f, s, envelope(t, msg.TypeHello, hello(1)))
	if sent := s.take(); len(sent) != 2 || sent[1].ID != first.ID {
		t.Fatalf("after hello = %+v, want the reply and %s", sent, first.ID)
	}
	f.g.notify(ctx, f.dev.ID) // first's back-off (2 s) has not passed
	if n := len(s.take()); n != 0 {
		t.Fatalf("%d envelopes re-sent before the back-off", n)
	}
	second := f.create(t, "ping", `{}`)
	f.g.notify(ctx, f.dev.ID)
	if sent := s.take(); len(sent) != 1 || sent[0].ID != second.ID || sent[0].Seq != 3 {
		t.Fatalf("after notify = %+v, want %s with seq 3", sent, second.ID)
	}
	f.g.notify(ctx, "no-such-device") // no session: nothing happens
}

func TestSweepAndRevoke(t *testing.T) {
	f := setup(t, noLimit)
	s := f.helloed(t)
	c := f.create(t, "ping", `{}`)
	f.g.sweep(ctx)
	if sent := s.take(); len(sent) != 1 || sent[0].ID != c.ID {
		t.Fatalf("after sweep = %+v, want %s", sent, c.ID)
	}
	f.g.revoke("no-such-device")
	f.g.revoke(f.dev.ID)
	if got := s.closedWith(); got != "revoked" {
		t.Fatalf("closed with %q, want revoked", got)
	}
}

// A revocation whose notification was lost (nothing listening) is caught by
// the sweep.
func TestResyncClosesTheSession(t *testing.T) {
	f := setup(t, noLimit)
	s := f.helloed(t)
	f.g.resync("no-such-device")
	f.g.resync(f.dev.ID)
	if got := s.closedWith(); got != "resync" {
		t.Fatalf("closed with %q, want resync", got)
	}
}

func TestRunResyncsOnABusChange(t *testing.T) {
	f := setup(t, noLimit)
	rctx, cancel := context.WithCancel(ctx)
	wait, err := f.g.run(rctx, f.pool)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); wait() }()
	s := f.helloed(t)
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pins.PutBus(ctx, f.dev.OrgID, f.dev.ID, p, msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the resync", func() bool { return s.closedWith() == "resync" })
}

func TestSweepClosesRevokedSessions(t *testing.T) {
	f := setup(t, noLimit)
	s := f.helloed(t)
	if err := f.devs.Revoke(ctx, f.dev.OrgID, f.dev.ID); err != nil {
		t.Fatal(err)
	}
	f.g.sweep(ctx)
	if got := s.closedWith(); got != "revoked" {
		t.Fatalf("closed with %q, want revoked", got)
	}
}

func TestRunListensForCommandsAndRevocations(t *testing.T) {
	f := setup(t, noLimit)
	if err := f.devs.MarkOnline(ctx, f.dev.OrgID, f.dev.ID, "1.0.0", 1, nil); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	wait, err := f.g.run(rctx, f.pool)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); wait() }()
	if f.online(t) {
		t.Fatal("run must mark every device offline first")
	}

	s := f.helloed(t)
	c := f.create(t, "ping", `{}`)
	var got []msg.Envelope
	eventually(t, "the notified command", func() bool { got = append(got, s.take()...); return len(got) > 0 })
	if got[0].ID != c.ID {
		t.Fatalf("pushed %+v, want %s", got[0], c.ID)
	}
	if err := f.devs.Revoke(ctx, f.dev.OrgID, f.dev.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the revocation", func() bool { return s.closedWith() == "revoked" })
}

func TestStatsStoredAndAlerted(t *testing.T) {
	f := setup(t, config.Limits{DeviceMsgsPerSec: 100, DeviceBurst: 10}) // hello and stats both pass
	s := f.helloed(t)
	recv(t, f, s, envelope(t, msg.TypeStats, msg.Stats{Tasks: []msg.TaskStats{{N: "sample_inputs", Ovr: alerts.OverrunThreshold}}}))
	if n := f.telemetryRows(t); n != 6 {
		t.Fatalf("stored %d values, want the task's 6", n)
	}
	as, err := f.al.List(ctx, f.dev.OrgID, f.dev.ID, true, "", 0)
	if err != nil || len(as) != 1 || as[0].Kind != alerts.KindTaskOverrun {
		t.Fatalf("alerts = %+v, %v", as, err)
	}
}

func TestHelloClearsInited(t *testing.T) {
	f := setup(t, noLimit)
	if _, err := f.pins.Attach(ctx, f.dev.OrgID, f.dev.ID, 60, "ssd1306"); err != nil {
		t.Fatal(err)
	}
	if err := store.InOrg(ctx, f.pool, f.dev.OrgID, func(tx pgx.Tx) error {
		return pins.SetInited(ctx, tx, f.dev.OrgID, f.dev.ID, 60, "ssd1306")
	}); err != nil {
		t.Fatal(err)
	}
	f.helloed(t)
	a, err := f.pins.AttachedAt(ctx, f.dev.OrgID, f.dev.ID, 60)
	if err != nil || a.Inited {
		t.Fatalf("after hello: %+v, %v; want inited false", a, err)
	}
}
