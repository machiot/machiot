package pins_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
)

func TestPutAndDeleteBus(t *testing.T) {
	s, pool, org, dev := setup(t)
	log := audit.New(pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Events = log
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	lctx, cancel := context.WithCancel(ctx)
	got := make(chan string, 4)
	wait, err := store.Listen(lctx, pool, pins.ResyncChannel, func(id string) { got <- id })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); wait() })
	on := msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}

	if _, err := s.PutBus(ctx, org, dev, p, msg.I2CBus{SDA: 4, SCL: 5, HZ: 400000}); !errors.Is(err, pins.ErrBusInvalid) {
		t.Fatalf("pair not in the profile: %v, want ErrBusInvalid", err)
	}
	setDesired(t, pool, org, dev, 21, msg.ModeOutput, ptr(1), nil)
	if _, err := s.PutBus(ctx, org, dev, p, on); !errors.Is(err, pins.ErrBusInvalid) || !strings.Contains(err.Error(), "pin 21") {
		t.Fatalf("SDA in output mode: %v, want ErrBusInvalid naming pin 21", err)
	}
	setDesired(t, pool, org, dev, 21, msg.ModeInput, nil, nil)
	b, err := s.PutBus(ctx, org, dev, p, on)
	if err != nil || b.Desired == nil || !reflect.DeepEqual(*b.Desired, on) || b.Reported != nil || !b.Pending() {
		t.Fatalf("PutBus = %+v, %v; want desired %+v, pending", b, err, on)
	}
	if m := pinByNumber(t, s, org, dev, 21).Mode; m != "" {
		t.Fatalf("pin 21 desired mode = %q after PutBus, want cleared", m)
	}
	if d := desiredJSON(t, s, org, dev); d != `{"pins":[],"config":{},"i2c":{"sda":21,"scl":22,"hz":400000}}` {
		t.Fatalf("desired = %s", d)
	}
	select {
	case id := <-got:
		if id != dev {
			t.Fatalf("resync for %q, want %q", id, dev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no resync notification after PutBus")
	}

	if err := s.Report(ctx, org, dev, msg.State{I2C: &on}); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.Bus(ctx, org, dev); b.Pending() {
		t.Fatalf("bus after the device reported it = %+v, want not pending", b)
	}
	// 16c ruling: off keeps the reported bus until the device's next state.
	b, err = s.DeleteBus(ctx, org, dev)
	if err != nil || b.Desired != nil || b.Reported == nil || !reflect.DeepEqual(*b.Reported, on) || !b.Pending() {
		t.Fatalf("DeleteBus = %+v, %v; want off, reported kept, pending", b, err)
	}
	if _, err := s.DeleteBus(ctx, org, "01NOSUCHDEVICE0000000000000"); !errors.Is(err, pins.ErrNotFound) {
		t.Fatalf("DeleteBus of an unknown device: %v, want ErrNotFound", err)
	}

	events, err := log.List(ctx, org, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]audit.Event{}
	for _, e := range events {
		kinds[e.Kind] = e
	}
	set, off := kinds[audit.I2CBusSet], kinds[audit.I2CBusOff]
	if len(events) != 2 || set.SubjectID != dev || set.Detail != "sda 21 scl 22 400000 Hz" || off.SubjectID != dev {
		t.Fatalf("audit = %+v, want one i2c_bus_set and one i2c_bus_off for %s", events, dev)
	}
}
