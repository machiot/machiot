package pins_test

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
)

func TestAttach(t *testing.T) {
	s, pool, org, dev := setup(t)
	log := audit.New(pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Events = log

	if l, err := s.ListAttached(ctx, org, dev); err != nil || l == nil || len(l) != 0 {
		t.Fatalf("ListAttached before = %v, %v; want empty", l, err)
	}
	a, err := s.Attach(ctx, org, dev, 60, "ssd1306")
	if err != nil || a.Addr != 60 || a.Driver != "ssd1306" || a.Inited || a.StreamMS != nil || a.Range != 1 || a.CreatedAt.IsZero() {
		t.Fatalf("Attach = %+v, %v", a, err)
	}
	if _, err := s.Attach(ctx, org, dev, 60, "ssd1306"); !errors.Is(err, pins.ErrAddrTaken) {
		t.Fatalf("second attach at 60: %v, want ErrAddrTaken", err)
	}
	for _, c := range []struct {
		addr   int
		driver string
	}{{7, "ssd1306"}, {120, "ssd1306"}, {61, "sh1106"}} {
		if _, err := s.Attach(ctx, org, dev, c.addr, c.driver); !errors.Is(err, pins.ErrAttachInvalid) {
			t.Errorf("Attach(%d, %s): %v, want ErrAttachInvalid", c.addr, c.driver, err)
		}
	}
	if _, err := s.Attach(ctx, org, "01NOSUCHDEVICE0000000000000", 60, "ssd1306"); !errors.Is(err, pins.ErrNotFound) {
		t.Fatalf("attach to an unknown device: %v, want ErrNotFound", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ('other', 'Other')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Attach(ctx, "other", dev, 61, "ssd1306"); !errors.Is(err, pins.ErrNotFound) {
		t.Fatalf("attach from another org: %v, want ErrNotFound", err)
	}
	if _, err := s.Attach(ctx, org, dev, 61, "ssd1306"); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListAttached(ctx, org, dev)
	if err != nil || len(l) != 2 || l[0].Addr != 60 || l[1].Addr != 61 {
		t.Fatalf("ListAttached = %+v, %v; want 60 then 61", l, err)
	}
	if got, err := s.AttachedAt(ctx, org, dev, 61); err != nil || got.Addr != 61 {
		t.Fatalf("AttachedAt(61) = %+v, %v", got, err)
	}
	if err := s.Detach(ctx, org, dev, 61); err != nil {
		t.Fatal(err)
	}
	if err := s.Detach(ctx, org, dev, 61); !errors.Is(err, pins.ErrNotFound) {
		t.Fatalf("second detach: %v, want ErrNotFound", err)
	}
	if _, err := s.AttachedAt(ctx, org, dev, 61); !errors.Is(err, pins.ErrNotFound) {
		t.Fatalf("AttachedAt after detach: %v, want ErrNotFound", err)
	}

	events, err := log.List(ctx, org, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, e := range events {
		if e.SubjectID != dev || e.Detail == "" {
			t.Errorf("event %+v, want subject %s and a detail", e, dev)
		}
		kinds[e.Kind]++
	}
	if len(events) != 3 || kinds[audit.I2CDeviceAttached] != 2 || kinds[audit.I2CDeviceDetached] != 1 {
		t.Fatalf("audit = %+v, want two attached and one detached", events)
	}
	if events[0].Kind != audit.I2CDeviceDetached || events[0].Detail != "ssd1306 at 61" {
		t.Fatalf("newest event = %+v, want i2c_device_detached \"ssd1306 at 61\"", events[0])
	}
}

func TestInited(t *testing.T) {
	s, pool, org, dev := setup(t)
	if _, err := s.Attach(ctx, org, dev, 60, "ssd1306"); err != nil {
		t.Fatal(err)
	}
	set := func(addr int) {
		t.Helper()
		if err := store.InOrg(ctx, pool, org, func(tx pgx.Tx) error {
			return pins.SetInited(ctx, tx, org, dev, addr, "ssd1306")
		}); err != nil {
			t.Fatal(err)
		}
	}
	inited := func() bool {
		t.Helper()
		a, err := s.AttachedAt(ctx, org, dev, 60)
		if err != nil {
			t.Fatal(err)
		}
		return a.Inited
	}
	set(61) // nothing attached at 61: not an error
	if inited() {
		t.Fatal("SetInited(61) marked 60")
	}
	set(60)
	if !inited() {
		t.Fatal("SetInited(60) left it false")
	}
	if err := s.ResetInited(ctx, org, dev); err != nil {
		t.Fatal(err)
	}
	if inited() {
		t.Fatal("ResetInited left it true")
	}
	if err := s.ResetInited(ctx, org, "01NOSUCHDEVICE0000000000000"); err != nil {
		t.Fatalf("ResetInited of a device with nothing attached: %v", err)
	}
}
