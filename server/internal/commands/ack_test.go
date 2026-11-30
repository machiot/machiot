package commands

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
)

func ack(ref string, s msg.Status, r msg.Reason, d string) msg.Ack {
	return msg.Ack{Ref: ref, S: s, R: r, D: json.RawMessage(d)}
}

func TestAckFirstWins(t *testing.T) {
	s, _, org, _, dev := setup(t)
	c := mustCreate(t, s, org, dev, "ping", "")
	now := c.Exp.Add(-10 * time.Second)
	clock(s, now)
	got, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", `{ "uptime": 5 }`))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != c.ID || got.Status != msg.StatusOK || got.Reason != "" || string(got.Result) != `{"uptime":5}` ||
		got.AckedAt == nil || !got.AckedAt.Equal(now) {
		t.Fatalf("acked %+v", got)
	}
	again, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusError, msg.ReasonBusy, ""))
	if !errors.Is(err, ErrDuplicate) || again.ID != c.ID || again.Status != msg.StatusOK {
		t.Fatalf("second ack = %+v, %v; want the first ack and ErrDuplicate", again, err)
	}
	if stored, err := s.Get(ctx, org, c.ID); err != nil || stored.Status != msg.StatusOK || stored.Reason != "" {
		t.Fatalf("stored %+v, %v", stored, err)
	}
	if due := mustDue(t, s, org, dev, true); len(due) != 0 {
		t.Fatalf("acked command still due: %+v", due)
	}
}

func TestAckStoresReason(t *testing.T) {
	s, _, org, _, dev := setup(t)
	c := mustCreate(t, s, org, dev, "pin.write", `{"p":6,"v":1}`)
	got, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusRejected, msg.ReasonReservedPin, ""))
	if err != nil || got.Status != msg.StatusRejected || got.Reason != msg.ReasonReservedPin || got.Result != nil {
		t.Fatalf("Ack = %+v, %v", got, err)
	}
}

func TestAckRejectsMalformed(t *testing.T) {
	s, _, org, _, dev := setup(t)
	c := mustCreate(t, s, org, dev, "ping", "")
	for _, a := range []msg.Ack{
		ack(c.ID, "done", "", ""),
		ack(c.ID, "OK", "", ""),
		ack(c.ID, msg.StatusRejected, "", ""),
		ack(c.ID, msg.StatusError, "", ""),
		ack(c.ID, msg.StatusRejected, "Busy", ""),
		ack(c.ID, msg.StatusOK, "", `{"v":`),
	} {
		if _, err := s.Ack(ctx, org, dev, a); !errors.Is(err, ErrInvalid) {
			t.Errorf("Ack(%+v) = %v, want ErrInvalid", a, err)
		}
	}
	if got, err := s.Get(ctx, org, c.ID); err != nil || got.Status != Pending || got.AckedAt != nil {
		t.Fatalf("after malformed acks: %+v, %v", got, err)
	}
}

func TestAckOnlyFromTheCommandsDevice(t *testing.T) {
	s, pool, org, reg, dev := setup(t)
	if _, err := pool.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ('other', 'Other')`); err != nil {
		t.Fatal(err)
	}
	c := mustCreate(t, s, org, dev, "ping", "")
	other := addDevice(t, reg, org)
	for _, tc := range []struct{ name, org, dev, ref string }{
		{"another device", org, other, c.ID},
		{"another org", "other", dev, c.ID},
		{"unknown command", org, dev, "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D"},
	} {
		if _, err := s.Ack(ctx, tc.org, tc.dev, ack(tc.ref, msg.StatusOK, "", "")); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", tc.name, err)
		}
	}
	if got, err := s.Get(ctx, org, c.ID); err != nil || got.Status != Pending || got.AckedAt != nil {
		t.Fatalf("after foreign acks: %+v, %v", got, err)
	}
}

// pinOf returns the stored state of one pin of dev.
func pinOf(t *testing.T, pool *pgxpool.Pool, org, dev string, p int) pins.Pin {
	t.Helper()
	list, err := pins.NewService(pool).List(ctx, org, dev)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list {
		if x.Pin == p {
			return x
		}
	}
	t.Fatalf("pin %d not stored", p)
	return pins.Pin{}
}

func sameInt(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func TestOkAckUpdatesReportedState(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	for _, tc := range []struct {
		name, args, d string
		pin           int
		mode          msg.Mode
		value         *int
	}{
		{"pin.write", `{"p":4,"v":1}`, "", 4, "", new(1)},
		{"pin.write", `{"p":4,"v":1}`, `{"v":0}`, 4, "", new(0)}, // the device's value wins
		{"pin.write", `{"p":7,"v":1}`, `{"v":null}`, 7, "", new(1)},
		{"pwm.set", `{"p":5,"duty":500}`, "", 5, msg.ModePWM, new(500)},
		{"pwm.set", `{"p":5,"duty":500}`, `{"v":480}`, 5, msg.ModePWM, new(480)},
		{"pin.mode", `{"p":6,"m":"input_pullup"}`, "", 6, msg.ModeInputPullup, nil},
		{"pin.read", `{"p":34}`, `{"v":2048}`, 34, "", new(2048)},
		{"pin.write", `{"p":8,"v":1}`, `{"v":5}`, 8, "", new(1)},               // out of range: the command's value
		{"pwm.set", `{"p":9,"duty":500}`, `{"v":99999}`, 9, msg.ModePWM, new(500)}, // out of range: the command's duty
	} {
		c := mustCreate(t, s, org, dev, tc.name, tc.args)
		if _, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", tc.d)); err != nil {
			t.Fatalf("%s %s: %v", tc.name, tc.args, err)
		}
		p := pinOf(t, pool, org, dev, tc.pin)
		if p.ReportedMode != tc.mode || !sameInt(p.ReportedValue, tc.value) {
			t.Errorf("%s %s d=%s: reported %q %v, want %q %v", tc.name, tc.args, tc.d,
				p.ReportedMode, p.ReportedValue, tc.mode, tc.value)
		}
	}
}

func TestOkAckIgnoresHugeReadValue(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	c := mustCreate(t, s, org, dev, "pin.read", `{"p":35}`)
	if _, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", `{"v":3000000000}`)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, org, c.ID); err != nil || got.Status != msg.StatusOK {
		t.Fatalf("command %+v, %v; want acked ok", got, err)
	}
	list, err := pins.NewService(pool).List(ctx, org, dev)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Pin == 35 && p.ReportedValue != nil {
			t.Fatalf("reported %v, want nothing", *p.ReportedValue)
		}
	}
}

func TestDuplicateAckDoesNotReapply(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	c := mustCreate(t, s, org, dev, "pin.write", `{"p":4,"v":1}`)
	if _, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", `{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", `{"v":0}`)); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("second ack error = %v, want ErrDuplicate", err)
	}
	if p := pinOf(t, pool, org, dev, 4); !sameInt(p.ReportedValue, new(1)) {
		t.Fatalf("reported %v, want 1", p.ReportedValue)
	}
}

func TestOtherAcksLeaveReportedState(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	for _, st := range []msg.Status{msg.StatusRejected, msg.StatusError, msg.StatusExpired} {
		c := mustCreate(t, s, org, dev, "pin.write", `{"p":4,"v":1}`)
		r := msg.ReasonReservedPin
		if st == msg.StatusExpired {
			r = ""
		}
		if _, err := s.Ack(ctx, org, dev, ack(c.ID, st, r, `{"v":1}`)); err != nil {
			t.Fatal(err)
		}
	}
	// pin.write no longer creates a desired row, so no row at all is also fine.
	list, err := pins.NewService(pool).List(ctx, org, dev)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.ReportedMode != "" || p.ReportedValue != nil {
			t.Fatalf("pin %d reported after failed acks: %q %v, want nothing", p.Pin, p.ReportedMode, p.ReportedValue)
		}
	}
}

func TestRefusedAckRollsBackDesiredState(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	acked := func(name, args string, st msg.Status) Command {
		t.Helper()
		c := mustCreate(t, s, org, dev, name, args)
		var r msg.Reason
		if st == msg.StatusRejected || st == msg.StatusError {
			r = msg.ReasonBusy
		}
		if _, err := s.Ack(ctx, org, dev, ack(c.ID, st, r, "")); err != nil {
			t.Fatalf("%s %s %s: %v", name, args, st, err)
		}
		return c
	}

	// Pin 4 is reported as output 1; a write of 0 is rejected.
	acked("pin.mode", `{"p":4,"m":"output"}`, msg.StatusOK)
	acked("pin.write", `{"p":4,"v":1}`, msg.StatusOK)
	acked("pin.write", `{"p":4,"v":0}`, msg.StatusRejected)
	if p := pinOf(t, pool, org, dev, 4); p.Mode != msg.ModeOutput || !sameInt(p.Value, new(1)) || p.Pending() {
		t.Fatalf("after a rejected write: desired %q %v, pending %v; want output 1, settled", p.Mode, p.Value, p.Pending())
	}

	// Pin 5 is reported as pwm with no duty; a failed pwm.set leaves no duty desired.
	acked("pin.mode", `{"p":5,"m":"pwm"}`, msg.StatusOK)
	acked("pwm.set", `{"p":5,"duty":500}`, msg.StatusError)
	if p := pinOf(t, pool, org, dev, 5); p.Mode != msg.ModePWM || p.Value != nil || p.Pending() {
		t.Fatalf("after a failed pwm.set: desired %q %v, pending %v; want pwm, no value, settled", p.Mode, p.Value, p.Pending())
	}

	// The refusal of an older command does not undo a newer one.
	old := mustCreate(t, s, org, dev, "pin.write", `{"p":4,"v":0}`)
	acked("pin.mode", `{"p":4,"m":"pwm"}`, msg.StatusOK)
	mustCreate(t, s, org, dev, "pwm.set", `{"p":4,"duty":300}`)
	if _, err := s.Ack(ctx, org, dev, ack(old.ID, msg.StatusRejected, msg.ReasonBusy, "")); err != nil {
		t.Fatal(err)
	}
	if p := pinOf(t, pool, org, dev, 4); p.Mode != msg.ModePWM || !sameInt(p.Value, new(300)) {
		t.Fatalf("a newer command was undone: desired %q %v, want pwm 300", p.Mode, p.Value)
	}

	// Expiry keeps the desired state: the device converges on reconnect.
	acked("pin.mode", `{"p":7,"m":"output"}`, msg.StatusOK)
	acked("pin.write", `{"p":7,"v":1}`, msg.StatusExpired)
	if p := pinOf(t, pool, org, dev, 7); p.Mode != msg.ModeOutput || !sameInt(p.Value, new(1)) || !p.Pending() {
		t.Fatalf("after expiry: desired %q %v, pending %v; want output 1, still pending", p.Mode, p.Value, p.Pending())
	}

	// A refused mode change takes its fail-safe value with it.
	acked("pin.mode", `{"p":6,"m":"input"}`, msg.StatusOK)
	acked("pin.mode", `{"p":6,"m":"output","fs":1}`, msg.StatusRejected)
	if p := pinOf(t, pool, org, dev, 6); p.Mode != msg.ModeInput || p.FailSafe != nil {
		t.Fatalf("after a refused mode change: mode %q, fail-safe %v; want input, none", p.Mode, p.FailSafe)
	}
}
