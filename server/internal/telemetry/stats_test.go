package telemetry

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
)

func TestIngestStats(t *testing.T) {
	f := setup(t, 256)
	f.s.Events = live.NewHub()
	ch, stop := f.s.Events.Follow(f.org, f.dev)
	defer stop()

	st := msg.Stats{
		Tasks: []msg.TaskStats{
			{N: "sample_inputs", C: 36000, Avg: 120, Max: 410, Ovr: 0, Jit: 35, Per: 10},
			{N: "bad name"},
			{N: strings.Repeat("x", 60)},
		},
		Loop:   &msg.LoopStats{Min: 80, Avg: 950, Max: 4200, CPU: 23},
		Mem:    &msg.MemStats{Free: 31840, Min: 28012, Blk: 20480},
		Net:    &msg.NetStats{CLat: 12, RC: 1, RSSI: -61},
		Health: &msg.HealthStats{Up: 3600, Reset: "power_on", WDN: 1},
	}
	if err := f.s.IngestStats(ctx, f.org, f.dev, t0.Add(-time.Minute), st); err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, r := range f.rows(t) {
		got[r.key] = r.v
	}
	if got["sys.task.sample_inputs.max"] != 410 || got["sys.loop.cpu"] != 23 || got["sys.mem.min"] != 28012 || got["sys.health.wdn"] != 1 || got["sys.net.rssi"] != -61 {
		t.Fatalf("stored %v", got)
	}
	if len(got) != 6+4+3+5+3 { // one task, loop, mem without stack, net with rssi, health without reset
		t.Fatalf("stored %d keys: %v", len(got), slices.Sorted(maps.Keys(got)))
	}
	if e := <-ch; e.Type != live.TypeStats || e.Data.(live.Telemetry).Values["sys.mem.free"] != 31840 {
		t.Fatalf("event %+v", e)
	}

	if err := f.s.IngestStats(ctx, f.org, f.dev, t0, msg.Stats{}); err != nil { // nothing to store
		t.Fatal(err)
	}
	var none *Service
	if err := none.IngestStats(ctx, f.org, f.dev, t0, st); err != nil {
		t.Fatal(err)
	}
}

// The watchdog and assertion alerts read sys.health.wdn and sys.health.asr, so
// they must be stored even when the device is at its key cap.
func TestIngestStatsHealthKeysBypassCap(t *testing.T) {
	f := setup(t, 2)
	if err := f.s.Ingest(ctx, f.org, f.dev, t0, msg.Telem{R: []msg.Reading{{K: "a", V: 1}, {K: "b", V: 1}}}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.IngestStats(ctx, f.org, f.dev, t0, msg.Stats{Health: &msg.HealthStats{Up: 1, WDN: 2, ASR: 3}}); err != nil {
		t.Fatal(err)
	}
	if got := keys(f.rows(t)); !slices.Contains(got, "sys.health.wdn") || !slices.Contains(got, "sys.health.asr") {
		t.Fatalf("health keys over the cap were dropped: %v", got)
	}
}

func TestIngestStatsTaskCap(t *testing.T) {
	f := setup(t, 256)
	var st msg.Stats
	for i := range MaxStatsTasks + 1 {
		st.Tasks = append(st.Tasks, msg.TaskStats{N: fmt.Sprintf("t%02d", i), C: 1})
	}
	if err := f.s.IngestStats(ctx, f.org, f.dev, t0.Add(-time.Minute), st); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range f.rows(t) {
		got[r.key] = true
	}
	if !got["sys.task.t15.c"] || got["sys.task.t16.c"] || len(got) != MaxStatsTasks*6 {
		t.Fatalf("stored %d keys, t16 stored: %v", len(got), got["sys.task.t16.c"])
	}
}
