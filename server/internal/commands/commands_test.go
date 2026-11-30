package commands

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

var ctx = context.Background()

// setup returns a command service, its pool, the default org, the device
// registry and one device in the org.
func setup(t *testing.T) (*Service, *pgxpool.Pool, string, *devices.Service, string) {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	reg := devices.NewService(pool, time.Minute)
	tok, err := reg.CreateToken(ctx, org.ID, "esp32-devkit", "d")
	if err != nil {
		t.Fatal(err)
	}
	p, err := reg.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	s := NewService(pool, config.Commands{DefaultTTL: 30 * time.Second, MaxTTL: time.Hour})
	return s, pool, org.ID, reg, p.DeviceID
}

func mustCreate(t *testing.T, s *Service, org, dev, name, args string) Command {
	t.Helper()
	c, err := s.Create(ctx, org, dev, New{Name: name, Args: json.RawMessage(args), CreatedBy: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestList(t *testing.T) {
	ctx := context.Background()
	s, _, org, _, dev := setup(t)
	a := mustCreate(t, s, org, dev, "ping", `{}`)
	b := mustCreate(t, s, org, dev, "reboot", `{}`)
	got, err := s.List(ctx, org, dev)
	if err != nil || len(got) != 2 || got[0].ID != b.ID || got[1].ID != a.ID {
		t.Fatalf("List = %+v, %v; want reboot then ping", got, err)
	}
	for _, c := range [][2]string{{"other-org", dev}, {org, "01NOSUCHDEVICE0000000000000"}} {
		if _, err := s.List(ctx, c[0], c[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("List(%s, %s): %v, want ErrNotFound", c[0], c[1], err)
		}
	}
}

func TestCreateStoresCommandAndDesiredState(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	before := time.Now()
	mustCreate(t, s, org, dev, "pin.mode", `{"p":4,"m":"output"}`)
	c := mustCreate(t, s, org, dev, "pin.write", `{ "p": 4, "v": 1 }`)
	if c.Status != Pending || c.Attempts != 0 || c.SentAt != nil || c.CreatedBy != "test" ||
		string(c.Args) != `{"p":4,"v":1}` {
		t.Fatalf("created %+v", c)
	}
	if lo, hi := before.Add(29*time.Second), before.Add(31*time.Second); c.Exp.Before(lo) || c.Exp.After(hi) || c.Exp.Nanosecond() != 0 {
		t.Fatalf("exp %v, want whole seconds about 30s from now", c.Exp)
	}
	got, err := s.Get(ctx, org, c.ID)
	if err != nil || got.ID != c.ID || got.Name != "pin.write" || got.DeviceID != dev {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	d, err := pins.NewService(pool).Desired(ctx, org, dev)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(d); string(b) != `{"pins":[{"p":4,"m":"output","v":1}],"config":{}}` {
		t.Fatalf("desired after pin.write = %s", b)
	}
}

func desiredPin(t *testing.T, pool *pgxpool.Pool, org, dev string, n int) (pins.Pin, bool) {
	t.Helper()
	list, err := pins.NewService(pool).List(ctx, org, dev)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Pin == n {
			return p, true
		}
	}
	return pins.Pin{}, false
}

func TestValueCommandsOnlyChangeTheValueOfAMatchingMode(t *testing.T) {
	for _, tc := range []struct{ name, mode, args, other string }{
		{"pin.write", "output", `{"p":4,"v":1}`, "input"},
		{"pwm.set", "pwm", `{"p":4,"duty":500}`, "input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, pool, org, _, dev := setup(t)
			// No row: the command is created, nothing is desired.
			if c := mustCreate(t, s, org, dev, tc.name, tc.args); c.Status != Pending {
				t.Fatalf("command %+v", c)
			}
			if p, ok := desiredPin(t, pool, org, dev, 4); ok {
				t.Fatalf("row created without pin.mode: %+v", p)
			}
			// Different mode: mode and value are untouched.
			mustCreate(t, s, org, dev, "pin.mode", `{"p":4,"m":"`+tc.other+`"}`)
			mustCreate(t, s, org, dev, tc.name, tc.args)
			if p, _ := desiredPin(t, pool, org, dev, 4); string(p.Mode) != tc.other || p.Value != nil {
				t.Fatalf("pin after rejected-mode command = %+v", p)
			}
			// Matching mode: the value is desired.
			mustCreate(t, s, org, dev, "pin.mode", `{"p":4,"m":"`+tc.mode+`"}`)
			mustCreate(t, s, org, dev, tc.name, tc.args)
			want := 1
			if tc.name == "pwm.set" {
				want = 500
			}
			if p, _ := desiredPin(t, pool, org, dev, 4); string(p.Mode) != tc.mode || p.Value == nil || *p.Value != want {
				t.Fatalf("pin after matching-mode command = %+v", p)
			}
		})
	}
}

func TestCreateNotifiesTheDevice(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	lctx, cancel := context.WithCancel(ctx)
	defer cancel()
	got := make(chan string, 1)
	wait, err := store.Listen(lctx, pool, NewChannel, func(p string) { got <- p })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); wait() }()
	mustCreate(t, s, org, dev, "ping", "")
	select {
	case p := <-got:
		if p != dev {
			t.Fatalf("payload %q, want device %q", p, dev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no notification")
	}
}

func TestCreateRejects(t *testing.T) {
	s, pool, org, reg, dev := setup(t)
	if _, err := s.Create(ctx, org, dev, New{Name: "pin.write", Args: json.RawMessage(`{"p":4,"V":1}`)}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad arguments: %v, want ErrInvalid", err)
	}
	if _, err := s.Create(ctx, org, dev, New{Name: "ping", TTL: 2 * time.Hour}); !errors.Is(err, ErrInvalid) {
		t.Errorf("TTL above max: %v, want ErrInvalid", err)
	}
	if _, err := s.Create(ctx, org, "nope", New{Name: "ping"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown device: %v, want ErrNotFound", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ('other', 'Other')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "other", dev, New{Name: "ping"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another org's device: %v, want ErrNotFound", err)
	}
	c := mustCreate(t, s, org, dev, "ping", "")
	if _, err := s.Get(ctx, "other", c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get from another org: %v, want ErrNotFound", err)
	}
	if err := reg.Revoke(ctx, org, dev); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, org, dev, New{Name: "ping"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("revoked device: %v, want ErrNotFound", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM commands`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d commands stored (err %v), want only the valid one", n, err)
	}
}

func TestCreateChecksTheBoard(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	create := func(name, args string) error {
		_, err := s.Create(ctx, org, dev, New{Name: name, Args: json.RawMessage(args), CreatedBy: "test"})
		return err
	}
	if err := create("i2c.scan", `{}`); !errors.Is(err, ErrDevice) {
		t.Fatalf("scan with the bus off: %v, want ErrDevice", err)
	}
	if err := store.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		return pins.SetBus(ctx, tx, org, dev, &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000})
	}); err != nil {
		t.Fatal(err)
	}
	if err := create("i2c.scan", `{}`); err != nil {
		t.Fatalf("scan with the bus on: %v", err)
	}
	if err := create("pin.mode", `{"p":21,"m":"output"}`); !errors.Is(err, ErrDevice) {
		t.Fatalf("pin.mode on SDA: %v, want ErrDevice", err)
	}
	if err := create("i2c.xfer", xferArgs(129)); !errors.Is(err, ErrDevice) {
		t.Fatalf("write over max_xfer: %v, want ErrDevice", err)
	}
	// 16 writes of 128 bytes pass every rule but make a 4 KiB+ envelope.
	ops := strings.TrimSuffix(strings.Repeat(`{"w":"`+strings.Repeat("ab", 128)+`"},`, 16), ",")
	if err := create("i2c.xfer", `{"a":60,"ops":[`+ops+`]}`); !errors.Is(err, ErrDevice) {
		t.Fatalf("envelope over max_envelope: %v, want ErrDevice", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM commands`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d commands stored (err %v), want only the scan", n, err)
	}
}

func TestCreateOTA(t *testing.T) {
	s, pool, org, _, dev := setup(t)
	args := json.RawMessage(`{"url":"https://iot.example.com/v1/device/firmware/f1","ver":"1.1.0","size":1,"sha256":"aa","sig":"MA=="}`)
	var c Command
	if err := store.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		var err error
		c, err = s.CreateOTA(ctx, tx, org, dev, args, "rollout:r1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if c.Name != "ota.start" || string(c.Status) != "pending" || c.CreatedBy != "rollout:r1" {
		t.Fatalf("command %+v", c)
	}
	if ttl := time.Until(c.Exp); ttl < 25*time.Second || ttl > 31*time.Second {
		t.Fatalf("exp in %s, want about commands.default_ttl", ttl)
	}
	got, err := s.Get(ctx, org, c.ID)
	if err != nil || got.ID != c.ID {
		t.Fatalf("get after commit: %+v, %v", got, err)
	}
	if _, err := s.Ack(ctx, org, dev, msg.Ack{Ref: c.ID, S: msg.StatusOK}); err != nil {
		t.Fatalf("ok ack of ota.start: %v", err)
	}
	if got, _ := s.Get(ctx, org, c.ID); got.Status != msg.StatusOK {
		t.Fatalf("status after ok ack = %q, want ok", got.Status)
	}

	err = store.InOrg(ctx, pool, "org-other", func(tx pgx.Tx) error {
		_, err := s.CreateOTA(ctx, tx, "org-other", dev, args, "rollout:r1")
		return err
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("other org: %v, want ErrNotFound", err)
	}
	if _, err := s.Create(ctx, org, dev, New{Name: "ota.start", Args: args}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Create still refuses ota.start: %v", err)
	}
}
