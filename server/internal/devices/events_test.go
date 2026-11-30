package devices_test

import (
	"context"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

func TestPresenceEvents(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	s := devices.NewService(pool, 15*time.Minute)
	s.Live = live.NewHub()
	ch, stop := s.Live.Subscribe(org.ID)
	defer stop()
	tok, err := s.CreateToken(ctx, org.ID, "esp32-devkit", "d")
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}

	for _, online := range []bool{true, false} {
		if online {
			err = s.MarkOnline(ctx, org.ID, p.DeviceID, "1.0.0", 1, nil)
		} else {
			err = s.MarkOffline(ctx, org.ID, p.DeviceID)
		}
		if err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-ch:
			if e.Type != live.TypePresence || e.DeviceID != p.DeviceID || e.Data != (live.Presence{Online: online}) {
				t.Fatalf("online=%v: got %+v", online, e)
			}
		default:
			t.Fatalf("online=%v: no event", online)
		}
	}

	if err := s.MarkOffline(ctx, org.ID, "missing"); err == nil {
		t.Fatal("MarkOffline of a missing device succeeded")
	}
	select {
	case e := <-ch:
		t.Fatalf("event for a failed change: %+v", e)
	default:
	}
}
