package telemetry

import (
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/msg"
)

func TestQueryRawAndBucketed(t *testing.T) {
	f := setup(t, 256)
	for i, v := range []float64{1, 3, 10} { // at t0-3m, t0-2m, t0-1m
		ts := t0.Add(time.Duration(i-3) * time.Minute)
		if err := f.s.Ingest(ctx, f.org, f.dev, ts, msg.Telem{R: []msg.Reading{{K: "a", V: v}}}); err != nil {
			t.Fatal(err)
		}
	}
	from, to := t0.Add(-time.Hour), t0

	raw, trunc, err := f.s.Query(ctx, f.org, f.dev, []string{"a", "none"}, from, to, 0)
	if err != nil {
		t.Fatal(err)
	}
	if trunc || len(raw) != 2 || raw[0].Key != "a" || len(raw[0].Points) != 3 || raw[0].Points[2].V != 10 ||
		raw[0].Points[0].Min != nil || raw[1].Key != "none" || len(raw[1].Points) != 0 {
		t.Fatalf("raw = %+v, truncated %v", raw, trunc)
	}

	// One hour buckets: t0 is 10:00, so all three fall in 09:00-10:00.
	b, _, err := f.s.Query(ctx, f.org, f.dev, []string{"a"}, from, to, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(b[0].Points) != 1 {
		t.Fatalf("buckets = %+v", b[0].Points)
	}
	p := b[0].Points[0]
	if !p.TS.Equal(t0.Add(-time.Hour)) || p.V != 14.0/3 || *p.Min != 1 || *p.Max != 10 {
		t.Fatalf("bucket = %+v (min %v max %v)", p, *p.Min, *p.Max)
	}

	ks, err := f.s.Keys(ctx, f.org, f.dev)
	if err != nil || len(ks) != 1 || ks[0] != "a" {
		t.Fatalf("keys = %v, %v", ks, err)
	}
	// Another organisation sees nothing, even with the right device ID.
	other, _, err := f.s.Query(ctx, "org-other", f.dev, []string{"a"}, from, to, 0)
	if err != nil || len(other[0].Points) != 0 {
		t.Fatalf("other org: %+v, %v", other, err)
	}
}
