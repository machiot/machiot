package pins_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/i2c"
	"github.com/machiot/machiot/server/internal/i2c/ads1115"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store"
)

func TestSetStream(t *testing.T) {
	s, pool, org, dev := setup(t)
	log := audit.New(pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Events = log
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	maxXfer := p.I2C.MaxXfer
	lctx, cancel := context.WithCancel(ctx)
	resync := make(chan string, 8)
	wait, err := store.Listen(lctx, pool, pins.ResyncChannel, func(id string) { resync <- id })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); wait() })
	expectResync := func(what string) {
		t.Helper()
		select {
		case id := <-resync:
			if id != dev {
				t.Fatalf("%s: resync for %q, want %q", what, id, dev)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no resync notification", what)
		}
	}
	for _, c := range []struct {
		addr   int
		driver string
	}{{72, "ads1115"}, {73, "ads1115"}, {60, "ssd1306"}} {
		if _, err := s.Attach(ctx, org, dev, c.addr, c.driver); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := s.SetStream(ctx, org, dev, maxXfer, 72, ptr(500), true, ptr(2)); !errors.Is(err, pins.ErrBusOff) {
		t.Fatalf("stream with the bus off: %v, want ErrBusOff", err)
	}
	if _, err := s.PutBus(ctx, org, dev, p, msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}); err != nil {
		t.Fatal(err)
	}
	expectResync("PutBus")
	for _, c := range []struct {
		name string
		addr int
		ms   *int
		rng  *int
		want error
	}{
		{"a display", 60, ptr(500), ptr(1), pins.ErrNotStreamable},
		{"too fast", 72, ptr(99), ptr(1), pins.ErrStreamInvalid},
		{"too slow", 72, ptr(60001), ptr(1), pins.ErrStreamInvalid},
		{"range 6", 72, ptr(500), ptr(6), pins.ErrStreamInvalid},
		{"nothing at 74", 74, ptr(500), ptr(1), pins.ErrNotFound},
	} {
		if _, err := s.SetStream(ctx, org, dev, maxXfer, c.addr, c.ms, true, c.rng); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}

	a, err := s.SetStream(ctx, org, dev, maxXfer, 72, ptr(500), true, ptr(2))
	if err != nil || a.StreamMS == nil || *a.StreamMS != 500 || a.Range != 2 {
		t.Fatalf("SetStream(72, 500 ms, range 2) = %+v, %v", a, err)
	}
	expectResync("stream on")
	d, err := s.Desired(ctx, org, dev)
	if err != nil {
		t.Fatal(err)
	}
	want := []msg.I2CJob{{J: 72, A: 72, Every: 500, Ops: ads1115.Driver{}.Job(72, i2c.Settings{Range: 2})}}
	if d.I2C == nil || !reflect.DeepEqual(d.I2C.Jobs, want) {
		t.Fatalf("desired i2c = %+v, want jobs %+v", d.I2C, want)
	}
	// Σ 1000000/every: 72 at 500 ms is 2000, 73 at 100 ms adds 10000; the
	// limit is 10000 (protocol §3.2).
	if _, err := s.SetStream(ctx, org, dev, maxXfer, 73, ptr(100), true, ptr(1)); !errors.Is(err, pins.ErrJobLimit) {
		t.Fatalf("stream over the rate limit: %v, want ErrJobLimit", err)
	}
	if a, _ := s.AttachedAt(ctx, org, dev, 73); a.StreamMS != nil {
		t.Fatalf("73 after the refused change = %+v, want not streaming", a)
	}
	// A range change on a chip that does not stream re-sends nothing.
	if _, err := s.SetStream(ctx, org, dev, maxXfer, 73, nil, true, ptr(3)); err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-resync:
		t.Fatalf("resync %q after a range change of a chip that does not stream", id)
	case <-time.After(300 * time.Millisecond):
	}

	if err := s.Detach(ctx, org, dev, 72); err != nil {
		t.Fatal(err)
	}
	expectResync("detach of a streaming chip")
	if _, err := s.SetStream(ctx, org, dev, maxXfer, 73, ptr(1000), true, ptr(3)); err != nil {
		t.Fatal(err)
	}
	expectResync("stream 73")
	if _, err := s.DeleteBus(ctx, org, dev); err != nil {
		t.Fatal(err)
	}
	expectResync("bus off")
	if a, _ := s.AttachedAt(ctx, org, dev, 73); a.StreamMS != nil || a.Range != 3 {
		t.Fatalf("73 after the bus went off = %+v, want not streaming, range 3 kept", a)
	}

	events, err := log.List(ctx, org, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	var details []string
	for _, e := range events {
		if e.Kind == audit.I2CStreamSet && e.SubjectID == dev {
			details = append(details, e.Detail)
		}
	}
	wantDetails := []string{ // newest first
		"ads1115 at 73: every 1000 ms, range 3",
		"ads1115 at 73: off, range 3",
		"ads1115 at 72: every 500 ms, range 2",
	}
	if !slices.Equal(details, wantDetails) {
		t.Fatalf("i2c_stream_set details = %q, want %q", details, wantDetails)
	}
}

// A PATCH that leaves a field out keeps what is stored now, not what the
// handler read before the row lock: a stale range must not undo a newer one.
func TestSetStreamKeepsOmittedFields(t *testing.T) {
	s, _, org, dev := setup(t)
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Attach(ctx, org, dev, 72, "ads1115"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutBus(ctx, org, dev, p, msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}); err != nil {
		t.Fatal(err)
	}
	// PATCH {range: 2}, then PATCH {stream_ms: 250} that read the row before it.
	if _, err := s.SetStream(ctx, org, dev, p.I2C.MaxXfer, 72, nil, false, ptr(2)); err != nil {
		t.Fatal(err)
	}
	a, err := s.SetStream(ctx, org, dev, p.I2C.MaxXfer, 72, ptr(250), true, nil)
	if err != nil || a.StreamMS == nil || *a.StreamMS != 250 || a.Range != 2 {
		t.Fatalf("after range 2 then stream 250 = %+v, %v; want 250 ms at range 2", a, err)
	}
	a, err = s.SetStream(ctx, org, dev, p.I2C.MaxXfer, 72, nil, false, ptr(3))
	if err != nil || a.StreamMS == nil || *a.StreamMS != 250 || a.Range != 3 {
		t.Fatalf("range 3 alone = %+v, %v; want stream kept at 250 ms", a, err)
	}
}
