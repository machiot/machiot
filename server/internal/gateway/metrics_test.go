package gateway

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/msg"
)

func TestCollectorsCount(t *testing.T) {
	f := setup(t, config.Limits{DeviceMsgsPerSec: 1, DeviceBurst: 3}) // the clock stands still
	s := f.helloed(t)                                                 // token 1
	st := envelope(t, msg.TypeState, msg.State{Pins: []msg.PinState{}})
	recv(t, f, s, st) // token 2
	recv(t, f, s, st) // token 3, same ID: a duplicate
	recv(t, f, s, st) // over the burst
	cs := f.g.Collectors()
	for _, tc := range []struct {
		name      string
		got, want float64
	}{
		{"connected", testutil.ToFloat64(cs[0]), 1},
		{"hello", testutil.ToFloat64(f.g.stats.received.WithLabelValues("hello")), 1},
		{"state", testutil.ToFloat64(f.g.stats.received.WithLabelValues("state")), 2},
		{"duplicate", testutil.ToFloat64(f.g.stats.dropped.WithLabelValues("duplicate")), 1},
		{"rate_limited", testutil.ToFloat64(f.g.stats.dropped.WithLabelValues("rate_limited")), 1},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %v, want %v", tc.name, tc.got, tc.want)
		}
	}
}

func TestTypeLabelKnownTypes(t *testing.T) {
	for _, typ := range []msg.Type{msg.TypeTelem, msg.TypeStats, msg.TypeI2C} {
		if got := typeLabel(typ); got != string(typ) {
			t.Errorf("typeLabel(%s) = %q, want %q", typ, got, typ)
		}
	}
}
