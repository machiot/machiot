package gateway

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/store"
)

func TestI2CSamples(t *testing.T) {
	f := setup(t, noLimit)
	org, dev := f.dev.OrgID, f.dev.ID
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pins.PutBus(ctx, org, dev, p, msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		addr   int
		driver string
	}{{72, "ads1115"}, {73, "ads1115"}, {60, "ssd1306"}} {
		if _, err := f.pins.Attach(ctx, org, dev, c.addr, c.driver); err != nil {
			t.Fatal(err)
		}
	}
	every, rng := 100, 1
	if _, err := f.pins.SetStream(ctx, org, dev, p.I2C.MaxXfer, 72, &every, true, &rng); err != nil {
		t.Fatal(err)
	}
	s := f.helloed(t)
	ms := t0.UnixMilli()
	four := []string{"0000", "0000", "0000", "0000"}
	recv(t, f, s, envelope(t, msg.TypeI2C, msg.I2CSamples{S: []msg.I2CSample{
		{J: 72, T: ms + 123, R: []string{"7FF0", "4000", "0001", "8000"}},
		{J: 72, T: ms + 223, R: []string{"0000", "0000", "0000", "8000"}},
		{J: 72, T: ms + 323, R: []string{"0000"}}, // bad_sample: one read, not four
		{J: 72, T: ms + 423, E: msg.ReasonNack},
		{J: 72, T: ms + 523, E: msg.ReasonNack},
		{J: 60, T: ms, R: four}, // not_streamer
		{J: 61, T: ms, R: four}, // unknown_chip
		{J: 73, T: ms, R: four}, // not_streaming
	}}))

	if n := f.telemetryRows(t); n != 8 {
		t.Fatalf("telemetry rows = %d, want 8 (two samples of four channels)", n)
	}
	if v := f.telemetryValue(t, "ads1115.0x48.a0"); v != 0 {
		t.Fatalf("latest a0 = %v, want 0", v)
	}
	if v := f.telemetryValue(t, "ads1115.0x48.a3"); math.Abs(v+4.096) > 1e-9 {
		t.Fatalf("latest a3 = %v, want -4.096", v)
	}
	var times []time.Time
	if err := store.System(ctx, f.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT ts FROM telemetry WHERE device_id = $1 AND key = 'ads1115.0x48.a0' ORDER BY ts`, dev)
		if err != nil {
			return err
		}
		times, err = pgx.CollectRows(rows, pgx.RowTo[time.Time])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := []time.Time{time.UnixMilli(ms + 123), time.UnixMilli(ms + 223)}; !slices.EqualFunc(times, want, time.Time.Equal) {
		t.Fatalf("a0 times = %v, want %v", times, want)
	}
	for reason, want := range map[string]float64{"unknown_chip": 1, "not_streamer": 1, "not_streaming": 1, "read_error": 2, "bad_sample": 1} {
		if got := testutil.ToFloat64(f.g.stats.i2cDropped.WithLabelValues(reason)); got != want {
			t.Errorf("dropped %s = %v, want %v", reason, got, want)
		}
	}

	open := func() []alerts.Alert {
		t.Helper()
		list, err := f.al.List(ctx, org, dev, true, "", 10)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if l := open(); len(l) != 1 || l[0].Kind != alerts.KindI2CRead || l[0].Subject != "0x48" ||
		l[0].Message != "ADS1115 0x48: nack" || l[0].Value != 2 {
		t.Fatalf("open alerts = %+v", l)
	}
	recv(t, f, s, envelope(t, msg.TypeI2C, msg.I2CSamples{S: []msg.I2CSample{{J: 72, T: ms + 623, E: msg.ReasonNack}}}))
	if l := open(); len(l) != 1 {
		t.Fatalf("open alerts after a second nack = %+v, want still one", l)
	}
}
