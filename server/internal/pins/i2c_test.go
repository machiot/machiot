package pins_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
)

func setBus(t *testing.T, pool *pgxpool.Pool, org, dev string, want *msg.I2CBus) {
	t.Helper()
	if err := store.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
		return pins.SetBus(ctx, tx, org, dev, want)
	}); err != nil {
		t.Fatal(err)
	}
}

func busOf(t *testing.T, s *pins.Service, org, dev string) pins.Bus {
	t.Helper()
	b, err := s.Bus(ctx, org, dev)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func reportBus(t *testing.T, s *pins.Service, org, dev string, got *msg.I2CBus) {
	t.Helper()
	if err := s.Report(ctx, org, dev, msg.State{I2C: got}); err != nil {
		t.Fatal(err)
	}
}

func TestBusDesiredAndReported(t *testing.T) {
	s, pool, org, dev := setup(t)
	if b := busOf(t, s, org, dev); b.Desired != nil || b.Reported != nil || b.Pending() {
		t.Fatalf("new device bus = %+v, want off and not pending", b)
	}

	on := &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}
	setBus(t, pool, org, dev, on)
	if got, want := desiredJSON(t, s, org, dev), `{"pins":[],"config":{},"i2c":{"sda":21,"scl":22,"hz":400000}}`; got != want {
		t.Fatalf("desired = %s, want %s", got, want)
	}
	if b := busOf(t, s, org, dev); !b.Pending() || b.Reported != nil {
		t.Fatalf("unreported bus = %+v, want pending", b)
	}

	reportBus(t, s, org, dev, on)
	if b := busOf(t, s, org, dev); b.Pending() || b.Reported == nil || !reflect.DeepEqual(*b.Reported, *on) {
		t.Fatalf("reported bus = %+v, want %+v and not pending", b, on)
	}

	// A refused bus keeps its err. The device has answered, so it is not pending.
	refused := &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000, Err: msg.ReasonBusError}
	reportBus(t, s, org, dev, refused)
	if b := busOf(t, s, org, dev); b.Pending() || b.Reported == nil || !reflect.DeepEqual(*b.Reported, *refused) {
		t.Fatalf("refused bus = %+v, want %+v and not pending", b, refused)
	}

	// Off: the desired bus goes, the reported one stays until the next state.
	setBus(t, pool, org, dev, nil)
	if got, want := desiredJSON(t, s, org, dev), `{"pins":[],"config":{}}`; got != want {
		t.Fatalf("desired after off = %s, want %s", got, want)
	}
	if b := busOf(t, s, org, dev); !b.Pending() || b.Desired != nil {
		t.Fatalf("bus after off = %+v, want pending until the device reports", b)
	}
	reportBus(t, s, org, dev, nil)
	if b := busOf(t, s, org, dev); b.Pending() || b.Reported != nil {
		t.Fatalf("bus after an off report = %+v, want off and not pending", b)
	}
}

func TestBusOfAnotherOrgIsNotFound(t *testing.T) {
	s, pool, _, dev := setup(t)
	if _, err := pool.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ('other', 'Other')`); err != nil {
		t.Fatal(err)
	}
	err := store.InOrg(ctx, pool, "other", func(tx pgx.Tx) error {
		return pins.SetBus(ctx, tx, "other", dev, &msg.I2CBus{SDA: 21, SCL: 22, HZ: 100000})
	})
	if !errors.Is(err, pins.ErrNotFound) {
		t.Fatalf("SetBus for another org's device: %v, want ErrNotFound", err)
	}
	if b := busOf(t, s, "other", dev); b.Desired != nil || b.Reported != nil {
		t.Fatalf("other org sees bus %+v, want none", b)
	}
}
