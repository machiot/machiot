package pins_test

import (
	"context"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

func TestPinEvents(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	devs := devices.NewService(pool, 15*time.Minute)
	tok, err := devs.CreateToken(ctx, org.ID, "esp32-devkit", "d")
	if err != nil {
		t.Fatal(err)
	}
	p, err := devs.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	s := pins.NewService(pool)
	s.Live = live.NewHub()
	ch, stop := s.Live.Subscribe(org.ID)
	defer stop()

	for name, change := range map[string]func() error{
		"Report":      func() error { return s.Report(ctx, org.ID, p.DeviceID, msg.State{}) },
		"ReportValue": func() error { return s.ReportValue(ctx, org.ID, p.DeviceID, 2, 1) },
	} {
		if err := change(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		select {
		case e := <-ch:
			if e.Type != live.TypePins || e.DeviceID != p.DeviceID || e.Data != nil {
				t.Fatalf("%s: got %+v", name, e)
			}
		default:
			t.Fatalf("%s: no event", name)
		}
	}
}
