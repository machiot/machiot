package ads1115_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/machiot/machiot/server/internal/i2c"
	"github.com/machiot/machiot/server/internal/i2c/ads1115"
	"github.com/machiot/machiot/server/internal/msg"
)

var _ i2c.Streamer = ads1115.Driver{}

func TestJobGolden(t *testing.T) {
	for _, c := range []struct {
		rng  int
		want string
	}{
		{1, `[{"w":"01C3E3"},{"d":2},{"w":"00"},{"r":2},{"w":"01D3E3"},{"d":2},{"w":"00"},{"r":2},{"w":"01E3E3"},{"d":2},{"w":"00"},{"r":2},{"w":"01F3E3"},{"d":2},{"w":"00"},{"r":2}]`},
		{0, `[{"w":"01C1E3"},{"d":2},{"w":"00"},{"r":2},{"w":"01D1E3"},{"d":2},{"w":"00"},{"r":2},{"w":"01E1E3"},{"d":2},{"w":"00"},{"r":2},{"w":"01F1E3"},{"d":2},{"w":"00"},{"r":2}]`},
		{5, `[{"w":"01CBE3"},{"d":2},{"w":"00"},{"r":2},{"w":"01DBE3"},{"d":2},{"w":"00"},{"r":2},{"w":"01EBE3"},{"d":2},{"w":"00"},{"r":2},{"w":"01FBE3"},{"d":2},{"w":"00"},{"r":2}]`},
	} {
		ops := ads1115.Driver{}.Job(0x48, i2c.Settings{Range: c.rng})
		b, err := json.Marshal(ops)
		if err != nil || string(b) != c.want {
			t.Errorf("range %d: Job = %s, %v\nwant %s", c.rng, b, err, c.want)
		}
		if r := msg.CheckJobs([]msg.I2CJob{{J: 0x48, A: 0x48, Every: 100, Ops: ops}}, 128); r != "" {
			t.Errorf("range %d: CheckJobs = %q, want the job to pass at 100 ms", c.rng, r)
		}
	}
}

func TestDecodeGolden(t *testing.T) {
	got, err := ads1115.Driver{}.Decode(0x48, i2c.Settings{Range: 1},
		[][]byte{{0x7F, 0xF0}, {0x40, 0x00}, {0x00, 0x01}, {0xFF, 0xFF}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"ads1115.0x48.a0": 4.094, "ads1115.0x48.a1": 2.048,
		"ads1115.0x48.a2": 0.000125, "ads1115.0x48.a3": -0.000125}
	if len(got) != len(want) {
		t.Fatalf("Decode = %v, want %v", got, want)
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || math.Abs(g-v) > 1e-9 {
			t.Errorf("%s = %v (present %v), want %v", k, g, ok, v)
		}
	}
	// -32768 reads as minus each PGA code's full scale.
	for rng, fs := range []float64{6.144, 4.096, 2.048, 1.024, 0.512, 0.256} {
		got, err := ads1115.Driver{}.Decode(0x4A, i2c.Settings{Range: rng},
			[][]byte{{0x80, 0x00}, {0, 0}, {0, 0}, {0, 0}})
		if err != nil || got["ads1115.0x4A.a0"] != -fs {
			t.Errorf("range %d: a0 = %v, %v; want %v", rng, got["ads1115.0x4A.a0"], err, -fs)
		}
	}
	for name, c := range map[string]struct {
		rng   int
		reads [][]byte
	}{
		"range 6":     {6, [][]byte{{0, 0}, {0, 0}, {0, 0}, {0, 0}}},
		"three reads": {1, [][]byte{{0, 0}, {0, 0}, {0, 0}}},
		"short read":  {1, [][]byte{{0, 0}, {0}, {0, 0}, {0, 0}}},
	} {
		if _, err := (ads1115.Driver{}).Decode(0x48, i2c.Settings{Range: c.rng}, c.reads); err == nil {
			t.Errorf("%s: Decode succeeded, want an error", name)
		}
	}
}
