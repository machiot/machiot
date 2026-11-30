package alerts

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store/storetest"
	"github.com/machiot/machiot/server/internal/telemetry"
)

var ctx = context.Background()

type fixture struct {
	s   *Service
	tel *telemetry.Service
	dev devices.Device
}

func setup(t *testing.T) *fixture {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	devs := devices.NewService(pool, 15*time.Minute)
	tok, err := devs.CreateToken(ctx, org.ID, "esp32-devkit", "al")
	if err != nil {
		t.Fatal(err)
	}
	p, err := devs.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	dev := devices.Device{ID: p.DeviceID, OrgID: org.ID, Board: "esp32-devkit"}
	tel := telemetry.NewService(pool, config.Telemetry{Retention: 90 * 24 * time.Hour, MaxKeysPerDevice: 256})
	if err := tel.Partitions(ctx); err != nil {
		t.Fatal(err)
	}
	return &fixture{s: NewService(pool), tel: tel, dev: dev}
}

func (f *fixture) open(t *testing.T) []Alert {
	t.Helper()
	as, err := f.s.List(ctx, f.dev.OrgID, f.dev.ID, true, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	return as
}

// report is a stats message as Check then IngestStats see it in the gateway.
func (f *fixture) report(t *testing.T, st msg.Stats) {
	t.Helper()
	if err := f.s.Check(ctx, f.dev, st); err != nil {
		t.Fatal(err)
	}
	if err := f.tel.IngestStats(ctx, f.dev.OrgID, f.dev.ID, time.Now(), st); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRaisesOncePerOpenAlert(t *testing.T) {
	f := setup(t)
	f.s.Events = live.NewHub()
	events, stop := f.s.Events.Subscribe(f.dev.OrgID)
	defer stop()
	// esp32-devkit has 327680 bytes: 10% is 32768.
	hot := msg.Stats{Tasks: []msg.TaskStats{{N: "sample_inputs", Ovr: OverrunThreshold}}, Mem: &msg.MemStats{Min: 32767}}
	f.report(t, hot)
	f.report(t, hot)
	as := f.open(t)
	if len(as) != 2 {
		t.Fatalf("open = %+v, want overrun and low memory once each", as)
	}
	if e := <-events; e.Type != live.TypeAlert {
		t.Fatalf("event %+v", e)
	}
	var overrun Alert
	for _, a := range as {
		if a.Kind == KindTaskOverrun {
			overrun = a
		}
	}
	if overrun.Subject != "sample_inputs" || overrun.Value != OverrunThreshold {
		t.Fatalf("overrun = %+v", overrun)
	}

	acked, err := f.s.Ack(ctx, f.dev.OrgID, overrun.ID, "user-1")
	if err != nil || acked.AckedAt == nil || acked.AckedBy != "user-1" {
		t.Fatalf("ack = %+v, %v", acked, err)
	}
	if again, err := f.s.Ack(ctx, f.dev.OrgID, overrun.ID, "user-2"); err != nil || again.AckedBy != "user-1" {
		t.Fatalf("second ack = %+v, %v; want unchanged", again, err)
	}
	f.report(t, hot) // acknowledged, so the next overrun raises a new alert
	if n := len(f.open(t)); n != 2 {
		t.Fatalf("open after ack and new overrun = %d, want 2", n)
	}
	all, _ := f.s.List(ctx, f.dev.OrgID, "", false, "", 0)
	if len(all) != 3 {
		t.Fatalf("all = %d, want 3", len(all))
	}
}

func TestCheckBelowThresholds(t *testing.T) {
	f := setup(t)
	f.report(t, msg.Stats{Tasks: []msg.TaskStats{{N: "sample_inputs", Ovr: OverrunThreshold - 1}}, Mem: &msg.MemStats{Min: 32768}})
	if as := f.open(t); len(as) != 0 {
		t.Fatalf("open = %+v", as)
	}
}

func TestCheckIgnoresUnsafeTaskNames(t *testing.T) {
	f := setup(t)
	f.report(t, msg.Stats{Tasks: []msg.TaskStats{{N: "bad name", Ovr: OverrunThreshold}}})
	if as := f.open(t); len(as) != 0 {
		t.Fatalf("open = %+v, want none for an invalid task name", as)
	}
}

func TestCheckConsidersAtMostMaxStatsTasks(t *testing.T) {
	f := setup(t)
	var tasks []msg.TaskStats
	for i := range telemetry.MaxStatsTasks {
		tasks = append(tasks, msg.TaskStats{N: fmt.Sprintf("t%d", i)})
	}
	tasks = append(tasks, msg.TaskStats{N: "late", Ovr: OverrunThreshold}) // the 17th task
	f.report(t, msg.Stats{Tasks: tasks})
	if as := f.open(t); len(as) != 0 {
		t.Fatalf("open = %+v, want none beyond %d tasks", as, telemetry.MaxStatsTasks)
	}
}

func TestCheckCounterIncreases(t *testing.T) {
	f := setup(t)
	f.report(t, msg.Stats{Health: &msg.HealthStats{WDN: 2, ASR: 0}}) // first report: nothing to compare with
	if n := len(f.open(t)); n != 0 {
		t.Fatalf("first report raised %d", n)
	}
	time.Sleep(1100 * time.Millisecond) // ts is stored to the second
	f.report(t, msg.Stats{Health: &msg.HealthStats{WDN: 3, ASR: 0}})
	as := f.open(t)
	if len(as) != 1 || as[0].Kind != KindWatchdog || as[0].Value != 3 {
		t.Fatalf("open = %+v, want one watchdog alert", as)
	}
}

func TestAckOtherOrgAndNil(t *testing.T) {
	f := setup(t)
	f.report(t, msg.Stats{Mem: &msg.MemStats{Min: 1}})
	id := f.open(t)[0].ID
	if _, err := f.s.Ack(ctx, "org-other", id, "u"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other org ack: %v, want ErrNotFound", err)
	}
	if as, _ := f.s.List(ctx, "org-other", "", false, "", 0); len(as) != 0 {
		t.Fatalf("other org sees %+v", as)
	}
	var none *Service
	if err := none.Check(ctx, f.dev, msg.Stats{Mem: &msg.MemStats{Min: 1}}); err != nil {
		t.Fatal(err)
	}
}
