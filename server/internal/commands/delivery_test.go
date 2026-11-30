package commands

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
)

// clock fixes the service's clock at t.
func clock(s *Service, t time.Time) { s.now = func() time.Time { return t } }

func mustDue(t *testing.T, s *Service, org, dev string, reconnect bool) []Command {
	t.Helper()
	got, err := s.Due(ctx, org, dev, reconnect)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestEnvelope(t *testing.T) {
	c := Command{ID: "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D", Name: "pin.write",
		Args: json.RawMessage(`{"p":4,"v":1}`), Exp: time.Unix(1700000030, 0)}
	e, err := c.Envelope()
	if err != nil {
		t.Fatal(err)
	}
	if e.V != msg.Version || e.ID != c.ID || e.T != msg.TypeCmd || e.Exp != 1700000030 || e.TS != 0 || e.Seq != 0 {
		t.Fatalf("envelope %+v", e)
	}
	if string(e.B) != `{"n":"pin.write","a":{"p":4,"v":1}}` {
		t.Fatalf("body %s", e.B)
	}
}

func TestDueBacksOff(t *testing.T) {
	s, _, org, _, dev := setup(t)
	c1 := mustCreate(t, s, org, dev, "ping", "")
	c2 := mustCreate(t, s, org, dev, "reboot", "")
	t0 := c1.Exp.Add(-20 * time.Second) // whole seconds, well before both exps
	steps := []struct {
		at        time.Duration
		reconnect bool
		attempts  int // of both returned commands; 0 = nothing due
	}{
		{0, false, 1},
		{1 * time.Second, false, 0},
		{2 * time.Second, false, 2}, // 2^1 s after the first send
		{5 * time.Second, false, 0},
		{6 * time.Second, false, 3}, // 2^2 s after the second send
		{7 * time.Second, false, 0},
		{7 * time.Second, true, 4}, // a reconnect ignores the back-off
	}
	for _, st := range steps {
		now := t0.Add(st.at)
		clock(s, now)
		got := mustDue(t, s, org, dev, st.reconnect)
		if st.attempts == 0 {
			if len(got) != 0 {
				t.Fatalf("at +%s: %d due, want none", st.at, len(got))
			}
			continue
		}
		if len(got) != 2 || got[0].ID != c1.ID || got[1].ID != c2.ID {
			t.Fatalf("at +%s: due %+v, want both commands in ID order", st.at, got)
		}
		for _, c := range got {
			if c.Attempts != st.attempts || c.SentAt == nil || !c.SentAt.Equal(now) {
				t.Fatalf("at +%s: attempts %d sent %v, want %d at %v", st.at, c.Attempts, c.SentAt, st.attempts, now)
			}
		}
	}
}

func TestDueCapsBackOffAndStopsAtExp(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	c, err := s.Create(ctx, org, dev, New{Name: "ping", TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	t0 := c.Exp.Add(-30 * time.Minute)
	if _, err := pool.Exec(ctx, `UPDATE commands SET attempts = 10, sent_at = $1 WHERE id = $2`, t0, c.ID); err != nil {
		t.Fatal(err)
	}
	clock(s, t0.Add(59*time.Second))
	if got := mustDue(t, s, org, dev, false); len(got) != 0 {
		t.Fatalf("due 59s after the 10th send: %+v", got)
	}
	clock(s, t0.Add(60*time.Second))
	if got := mustDue(t, s, org, dev, false); len(got) != 1 || got[0].Attempts != 11 {
		t.Fatalf("due 60s after the 10th send = %+v, want the command with 11 attempts", got)
	}
	clock(s, c.Exp)
	if got := mustDue(t, s, org, dev, true); len(got) != 0 {
		t.Fatalf("due at exp: %+v", got)
	}
	clock(s, t0)
	if got := mustDue(t, s, "other", dev, true); len(got) != 0 {
		t.Fatalf("due from another org: %+v", got)
	}
	if got := mustDue(t, s, org, "nope", true); len(got) != 0 {
		t.Fatalf("due for an unknown device: %+v", got)
	}
}

// A command retried for hours must not overflow power(2, attempts).
func TestDueSurvivesManyAttempts(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	c := mustCreate(t, s, org, dev, "ping", "")
	t0 := c.Exp.Add(-5 * time.Minute)
	if _, err := pool.Exec(ctx, `UPDATE commands SET attempts = 2000, sent_at = $1 WHERE id = $2`, t0, c.ID); err != nil {
		t.Fatal(err)
	}
	clock(s, t0.Add(time.Minute))
	if got, err := s.DueDevices(ctx); err != nil || len(got) != 1 {
		t.Fatalf("due devices = %v, %v; want [%s]", got, err, dev)
	}
	if got := mustDue(t, s, org, dev, false); len(got) != 1 || got[0].Attempts != 2001 {
		t.Fatalf("due = %+v, want the command with 2001 attempts", got)
	}
}

// addDevice provisions one more device in org and returns its ID.
func addDevice(t *testing.T, reg *devices.Service, org string) string {
	t.Helper()
	tok, err := reg.CreateToken(ctx, org, "esp32-devkit", "d")
	if err != nil {
		t.Fatal(err)
	}
	p, err := reg.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	return p.DeviceID
}

func TestDueDevices(t *testing.T) {
	s, pool, org, reg, dev := setup(t)
	if _, err := pool.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ('other', 'Other')`); err != nil {
		t.Fatal(err)
	}
	dev2 := addDevice(t, reg, org)
	dev3 := addDevice(t, reg, "other")
	c := mustCreate(t, s, org, dev, "ping", "")
	mustCreate(t, s, org, dev2, "ping", "")
	mustCreate(t, s, "other", dev3, "ping", "")
	t0 := c.Exp.Add(-20 * time.Second)

	clock(s, t0)
	mustDue(t, s, org, dev, false) // dev's command is now sent, so it waits 2s
	check := func(at time.Duration, want ...string) {
		t.Helper()
		clock(s, t0.Add(at))
		got, err := s.DueDevices(ctx)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("at +%s: due devices %v, want %v", at, got, want)
		}
	}
	check(time.Second, dev2, dev3)
	check(time.Second, dev2, dev3) // asking marks nothing sent
	check(2*time.Second, dev, dev2, dev3)
	check(time.Minute) // every command has expired
}

func TestExpiryBoundary(t *testing.T) {
	s, _, org, _, dev := setup(t)
	c := mustCreate(t, s, org, dev, "ping", "")

	clock(s, c.Exp.Add(-time.Microsecond))
	if n, err := s.ExpireDue(ctx); err != nil || n != 0 {
		t.Fatalf("ExpireDue just before exp = %d, %v; want 0", n, err)
	}
	if due := mustDue(t, s, org, dev, true); len(due) != 1 {
		t.Fatalf("just before exp: %d due, want 1", len(due))
	}

	clock(s, c.Exp)
	if due := mustDue(t, s, org, dev, true); len(due) != 0 {
		t.Fatalf("at exp: %d due, want none", len(due))
	}
	if n, err := s.ExpireDue(ctx); err != nil || n != 1 {
		t.Fatalf("ExpireDue at exp = %d, %v; want 1", n, err)
	}
	if n, err := s.ExpireDue(ctx); err != nil || n != 0 {
		t.Fatalf("second ExpireDue = %d, %v; want 0", n, err)
	}
	if got, err := s.Get(ctx, org, c.ID); err != nil || got.Status != msg.StatusExpired || got.AckedAt != nil {
		t.Fatalf("after sweep: %+v, %v", got, err)
	}

	// The device did run it and its ack arrives late: the ack wins, once.
	got, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", ""))
	if err != nil || got.Status != msg.StatusOK || got.AckedAt == nil {
		t.Fatalf("late ack = %+v, %v", got, err)
	}
	if _, err := s.Ack(ctx, org, dev, ack(c.ID, msg.StatusOK, "", "")); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("second late ack: %v, want ErrDuplicate", err)
	}
	if n, err := s.ExpireDue(ctx); err != nil || n != 0 {
		t.Fatalf("ExpireDue after the ack = %d, %v; want 0", n, err)
	}
	if got, err := s.Get(ctx, org, c.ID); err != nil || got.Status != msg.StatusOK {
		t.Fatalf("stored after late ack: %+v, %v", got, err)
	}
}

func TestRunSweeperExpiresEveryOrg(t *testing.T) {
	s, pool, org, reg, dev := setup(t)
	if _, err := pool.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ('other', 'Other')`); err != nil {
		t.Fatal(err)
	}
	dev2 := addDevice(t, reg, "other")
	c1 := mustCreate(t, s, org, dev, "ping", "")
	c2 := mustCreate(t, s, "other", dev2, "ping", "")
	clock(s, c2.Exp.Add(time.Second)) // set before the sweeper starts: it reads s.now

	sctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		s.RunSweeper(sctx, 10*time.Millisecond, slog.New(slog.DiscardHandler))
		close(done)
	}()
	defer func() { cancel(); <-done }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		a, err1 := s.Get(ctx, org, c1.ID)
		b, err2 := s.Get(ctx, "other", c2.ID)
		if err := errors.Join(err1, err2); err != nil {
			t.Fatal(err)
		}
		if a.Status == msg.StatusExpired && b.Status == msg.StatusExpired {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("not expired after 5s: %s, %s", a.Status, b.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
