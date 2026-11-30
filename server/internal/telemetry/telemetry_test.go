package telemetry

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

var (
	ctx = context.Background()
	t0  = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
)

type fixture struct {
	s        *Service
	pool     *pgxpool.Pool
	org, dev string
	now      time.Time
}

// setup provisions one device and creates the partitions around t0.
func setup(t *testing.T, maxKeys int) *fixture {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	devs := devices.NewService(pool, 15*time.Minute)
	tok, err := devs.CreateToken(ctx, org.ID, "esp32-devkit", "tel")
	if err != nil {
		t.Fatal(err)
	}
	p, err := devs.Provision(ctx, tok.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{pool: pool, org: org.ID, dev: p.DeviceID, now: t0}
	f.s = f.service(maxKeys)
	if err := f.s.Partitions(ctx); err != nil {
		t.Fatal(err)
	}
	return f
}

// service is a fresh Service on the same database, as after a restart.
func (f *fixture) service(maxKeys int) *Service {
	s := NewService(f.pool, config.Telemetry{Retention: 90 * 24 * time.Hour, MaxKeysPerDevice: maxKeys})
	s.Now = func() time.Time { return f.now }
	return s
}

type row struct {
	ts  time.Time
	key string
	v   float64
}

func (f *fixture) rows(t *testing.T) []row {
	t.Helper()
	var out []row
	err := store.System(ctx, f.pool, func(tx pgx.Tx) error {
		rs, err := tx.Query(ctx, `SELECT ts, key, value FROM telemetry WHERE device_id = $1 ORDER BY key, ts`, f.dev)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rs, func(r pgx.CollectableRow) (row, error) {
			var x row
			err := r.Scan(&x.ts, &x.key, &x.v)
			return x, err
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func keys(rs []row) []string {
	var ks []string
	for _, r := range rs {
		ks = append(ks, r.key)
	}
	return ks
}

func TestIngestStoresReadingsAndHealth(t *testing.T) {
	f := setup(t, 256)
	err := f.s.Ingest(ctx, f.org, f.dev, t0.Add(-time.Minute),
		msg.Telem{R: []msg.Reading{{K: "adc.34", V: 2048}}, H: map[string]float64{"rssi": -61}})
	if err != nil {
		t.Fatal(err)
	}
	got := f.rows(t)
	want := []row{{t0.Add(-time.Minute), "adc.34", 2048}, {t0.Add(-time.Minute), "sys.rssi", -61}}
	if len(got) != 2 || !got[0].ts.Equal(want[0].ts) || got[0].key != want[0].key || got[0].v != want[0].v ||
		got[1].key != want[1].key || got[1].v != want[1].v {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	if n := testutil.ToFloat64(f.s.Collectors()[0]); n != 2 {
		t.Errorf("machiotd_telemetry_rows_total = %v, want 2", n)
	}
}

func TestIngestRejectsReservedAndBadKeys(t *testing.T) {
	f := setup(t, 256)
	for _, tm := range []msg.Telem{
		{R: []msg.Reading{{K: "sys.rssi", V: 1}}},              // reserved for the server
		{R: []msg.Reading{{K: "adc 34", V: 1}}},                // space
		{R: []msg.Reading{{K: "", V: 1}}},                      // empty
		{H: map[string]float64{"a/b": 1}},                      // slash
		{R: []msg.Reading{{K: strings.Repeat("a", 65), V: 1}}}, // too long
	} {
		if err := f.s.Ingest(ctx, f.org, f.dev, t0, tm); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v, want ErrInvalid", tm, err)
		}
	}
	if rs := f.rows(t); len(rs) != 0 {
		t.Errorf("stored %v, want nothing", rs)
	}
}

func TestIngestClampsTimestamps(t *testing.T) {
	f := setup(t, 256)
	for _, ts := range []time.Time{t0.Add(-48 * time.Hour), t0.Add(time.Hour), t0.Add(-time.Hour)} {
		if err := f.s.Ingest(ctx, f.org, f.dev, ts, msg.Telem{R: []msg.Reading{{K: "k", V: 1}}}); err != nil {
			t.Fatal(err)
		}
	}
	var got []time.Time
	for _, r := range f.rows(t) {
		got = append(got, r.ts.UTC())
	}
	slices.SortFunc(got, time.Time.Compare)
	want := []time.Time{t0.Add(-time.Hour), t0, t0} // 48 h ago and 1 h ahead become now
	if !slices.EqualFunc(got, want, time.Time.Equal) {
		t.Fatalf("ts = %v, want %v", got, want)
	}
}

func TestIngestCapsKeysPerDevice(t *testing.T) {
	f := setup(t, 2)
	r := func(ks ...string) msg.Telem {
		var tm msg.Telem
		for _, k := range ks {
			tm.R = append(tm.R, msg.Reading{K: k, V: 1})
		}
		return tm
	}
	if err := f.s.Ingest(ctx, f.org, f.dev, t0, r("c", "a", "b")); err != nil {
		t.Fatal(err)
	}
	if got := keys(f.rows(t)); !slices.Equal(got, []string{"a", "b"}) { // new keys are admitted in sorted order
		t.Fatalf("after the first message: %v, want [a b]", got)
	}
	// A restarted server reads the known keys back from telemetry_keys.
	again := f.service(2)
	if err := again.Ingest(ctx, f.org, f.dev, t0, r("a", "d")); err != nil {
		t.Fatal(err)
	}
	if got := keys(f.rows(t)); !slices.Equal(got, []string{"a", "a", "b"}) {
		t.Fatalf("after the restart: %v, want [a a b]", got)
	}
}

func TestIngestPublishes(t *testing.T) {
	f := setup(t, 256)
	f.s.Events = live.NewHub()
	events, stop := f.s.Events.Follow(f.org, f.dev)
	defer stop()
	if err := f.s.Ingest(ctx, f.org, f.dev, t0, msg.Telem{R: []msg.Reading{{K: "adc.34", V: 7}}}); err != nil {
		t.Fatal(err)
	}
	e := <-events
	tel, ok := e.Data.(live.Telemetry)
	if e.Type != live.TypeTelemetry || e.DeviceID != f.dev || !ok || tel.TS != t0.Unix() || tel.Values["adc.34"] != 7 {
		t.Fatalf("event = %+v", e)
	}
}

func TestIngestNilService(t *testing.T) {
	var s *Service
	if err := s.Ingest(ctx, "o", "d", t0, msg.Telem{R: []msg.Reading{{K: "k", V: 1}}}); err != nil {
		t.Fatal(err)
	}
}

func TestIngestAtKeepsMillisecondsAndClamps(t *testing.T) {
	f := setup(t, 256)
	f.s.Events = live.NewHub()
	events, stop := f.s.Events.Follow(f.org, f.dev)
	defer stop()
	env := t0.Add(-2 * time.Second)
	a, b := t0.Add(-1877*time.Millisecond), t0.Add(-1777*time.Millisecond)
	err := f.s.IngestAt(ctx, f.org, f.dev, env, []Sample{
		{T: a, Values: map[string]float64{"k": 1.5}},
		{T: b, Values: map[string]float64{"k": 2.5}},
		{T: t0.Add(-48 * time.Hour), Values: map[string]float64{"k": 3.5}}, // a bad clock: stored at env
	})
	if err != nil {
		t.Fatal(err)
	}
	// The envelope is an hour ahead too, so the sample falls back to now.
	if err := f.s.IngestAt(ctx, f.org, f.dev, t0.Add(time.Hour), []Sample{
		{T: t0.Add(2 * time.Hour), Values: map[string]float64{"k": 4.5}},
	}); err != nil {
		t.Fatal(err)
	}
	var got []row
	for _, r := range f.rows(t) {
		got = append(got, row{r.ts.UTC(), r.key, r.v})
	}
	want := []row{{env, "k", 3.5}, {a, "k", 1.5}, {b, "k", 2.5}, {t0, "k", 4.5}}
	if !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	if n := testutil.ToFloat64(f.s.Collectors()[0]); n != 4 {
		t.Fatalf("rows counter = %v, want 4", n)
	}
	e := <-events // one event per sample, in order
	if tel, ok := e.Data.(live.Telemetry); !ok || tel.TS != a.Unix() || tel.Values["k"] != 1.5 {
		t.Fatalf("first event = %+v", e)
	}
	for range 3 {
		<-events
	}
	var s *Service
	if err := s.IngestAt(ctx, "o", "d", t0, []Sample{{T: t0, Values: map[string]float64{"k": 1}}}); err != nil {
		t.Fatal(err)
	}
}

func partitions(t *testing.T, f *fixture) []string {
	t.Helper()
	var names []string
	err := store.System(ctx, f.pool, func(tx pgx.Tx) error {
		rs, err := tx.Query(ctx, `SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
			WHERE i.inhparent = 'telemetry'::regclass ORDER BY 1`)
		if err != nil {
			return err
		}
		names, err = pgx.CollectRows(rs, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestPartitionsCreateAndDrop(t *testing.T) {
	f := setup(t, 256) // t0 is 1 March 10:00 UTC, so 24 h earlier is in February
	if got, want := partitions(t, f), []string{"telemetry_y2026m02", "telemetry_y2026m03", "telemetry_y2026m04"}; !slices.Equal(got, want) {
		t.Fatalf("at t0: %v, want %v", got, want)
	}
	if err := f.s.Partitions(ctx); err != nil { // idempotent
		t.Fatal(err)
	}
	// 15 June with 90 days of retention: keep partitions ending after 17 March.
	f.now = time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	if err := f.s.Partitions(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{"telemetry_y2026m03", "telemetry_y2026m04", "telemetry_y2026m06", "telemetry_y2026m07"}
	if got := partitions(t, f); !slices.Equal(got, want) {
		t.Fatalf("on 15 June: %v, want %v", got, want) // February dropped; May was never needed
	}
}
