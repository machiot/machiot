package devicemodel

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

// busESP32 returns an ESP32 with the bus running on 21/22 at 400 kHz.
func busESP32(t *testing.T) *Device {
	t.Helper()
	d := newESP32(t)
	d.Apply(msg.Desired{I2C: &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}})
	if b := d.I2C(); b == nil || b.Err != "" {
		t.Fatalf("bus = %+v, want running", b)
	}
	return d
}

func TestApplyI2C(t *testing.T) {
	noCap, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	noCap.Caps = slices.DeleteFunc(slices.Clone(noCap.Caps), func(c string) bool { return c == "i2c" })
	noCap.I2C = nil

	tests := []struct {
		name string
		prof *profiles.Profile // nil: esp32-devkit
		want *msg.I2CBus
		pins string // after Apply; pins 21 and 4 start as outputs
	}{
		{"on", nil, &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000},
			`[{"p":4,"m":"output","v":0,"fs":0}]`},
		{"speed not in profile", nil, &msg.I2CBus{SDA: 21, SCL: 22, HZ: 1000000, Err: msg.ReasonInvalid},
			`[{"p":4,"m":"output","v":0,"fs":0},{"p":21,"m":"output","v":0,"fs":0}]`},
		{"pair not in profile", nil, &msg.I2CBus{SDA: 22, SCL: 21, HZ: 400000, Err: msg.ReasonInvalid},
			`[{"p":4,"m":"output","v":0,"fs":0},{"p":21,"m":"output","v":0,"fs":0}]`},
		{"board without i2c", &noCap, &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000, Err: msg.ReasonUnsupported},
			`[{"p":4,"m":"output","v":0,"fs":0},{"p":21,"m":"output","v":0,"fs":0}]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newESP32(t)
			if tt.prof != nil {
				d = New(*tt.prof)
			}
			fs := 0
			d.SetPin(msg.PinState{P: 4, M: msg.ModeOutput, FS: &fs})
			d.SetPin(msg.PinState{P: 21, M: msg.ModeOutput, FS: &fs})
			want := *tt.want
			want.Err = ""
			d.Apply(msg.Desired{I2C: &want})
			if got := d.I2C(); got == nil || !reflect.DeepEqual(*got, *tt.want) {
				t.Fatalf("I2C() = %+v, want %+v", got, tt.want)
			}
			wantPins(t, d, tt.pins)
		})
	}
}

func TestApplyI2CBeforePins(t *testing.T) {
	d := newESP32(t)
	d.Apply(msg.Desired{
		I2C:  &msg.I2CBus{SDA: 21, SCL: 22, HZ: 100000},
		Pins: []msg.PinState{{P: 21, M: msg.ModeOutput, V: 1}, {P: 4, M: msg.ModeOutput, V: 1}},
	})
	wantPins(t, d, `[{"p":4,"m":"output","v":1,"fs":0}]`)
	snap, _ := json.Marshal(d.Snapshot())
	if !strings.Contains(string(snap), `"i2c":{"sda":21,"scl":22,"hz":100000}`) {
		t.Fatalf("Snapshot = %s, want the bus in it", snap)
	}
	d.Apply(msg.Desired{})
	if d.I2C() != nil {
		t.Fatalf("I2C() = %+v after Apply without a bus, want nil", d.I2C())
	}
}

func TestBusPinsAreReserved(t *testing.T) {
	d := busESP32(t)
	for i, c := range []struct{ name, args string }{
		{"pin.mode", `{"p":21,"m":"output"}`},
		{"pin.read", `{"p":22}`},
		{"pin.write", `{"p":21,"v":1}`},
		{"pwm.set", `{"p":22,"duty":10}`},
	} {
		wantAck(t, d.Handle(cmd(id(i+1), c.name, c.args), now), msg.StatusRejected, msg.ReasonReservedPin)
	}
	d.Apply(msg.Desired{})
	wantAck(t, d.Handle(cmd(id(9), "pin.mode", `{"p":21,"m":"output"}`), now), msg.StatusOK, "")
}

func TestI2CScan(t *testing.T) {
	d := busESP32(t)
	d.SetChip(0x76, []byte{0x60})
	d.SetChip(0x3C, nil)
	d.SetChip(0x03, nil) // reserved address: never probed
	got := d.Handle(cmd(id(1), "i2c.scan", `{}`), now)
	wantAck(t, got, msg.StatusOK, "")
	if string(got.D) != `{"found":[60,118]}` {
		t.Fatalf("d = %s", got.D)
	}

	empty := busESP32(t)
	if got := empty.Handle(cmd(id(1), "i2c.scan", `{}`), now); string(got.D) != `{"found":[]}` {
		t.Fatalf("empty bus d = %s, want {\"found\":[]}", got.D)
	}
	off := newESP32(t)
	wantAck(t, off.Handle(cmd(id(1), "i2c.scan", `{}`), now), msg.StatusRejected, msg.ReasonUnsupported)
}

func TestI2CXfer(t *testing.T) {
	tests := []struct {
		name, args string
		s          msg.Status
		r          msg.Reason
		d          string
	}{
		{"register read", `{"a":118,"ops":[{"w":"d0"},{"r":1}]}`, msg.StatusOK, "", `{"r":["60"]}`},
		{"read past the data is zeros", `{"a":118,"ops":[{"r":3}]}`, msg.StatusOK, "", `{"r":["600100"]}`},
		{"two reads", `{"a":118,"ops":[{"r":1},{"r":2}]}`, msg.StatusOK, "", `{"r":["60","6001"]}`},
		{"write only", `{"a":60,"ops":[{"w":"00AE"}]}`, msg.StatusOK, "", `{"r":[]}`},
		{"no chip", `{"a":61,"ops":[{"w":"00"}]}`, msg.StatusError, msg.ReasonNack, `{"op":0}`},
		{"address too low", `{"a":7,"ops":[{"r":1}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"address too high", `{"a":120,"ops":[{"r":1}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"no address", `{"ops":[{"r":1}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"no ops", `{"a":60,"ops":[]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"17 ops", `{"a":60,"ops":[` + strings.Repeat(`{"r":1},`, 16) + `{"r":1}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"op with both", `{"a":60,"ops":[{"w":"00","r":1}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"op with neither", `{"a":60,"ops":[{}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"op key in capitals", `{"a":60,"ops":[{"W":"00"}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"odd hex", `{"a":60,"ops":[{"w":"0AE"}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"hex with a space", `{"a":60,"ops":[{"w":"00 AE"}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"empty write", `{"a":60,"ops":[{"w":""}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"write over max_xfer", `{"a":60,"ops":[{"w":"` + strings.Repeat("00", 129) + `"}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"read zero", `{"a":60,"ops":[{"r":0}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"read over max_xfer", `{"a":60,"ops":[{"r":129}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"reads over 512", `{"a":60,"ops":[{"r":128},{"r":128},{"r":128},{"r":128},{"r":1}]}`, msg.StatusRejected, msg.ReasonInvalid, ""},
		{"reads of exactly 512", `{"a":60,"ops":[{"r":128},{"r":128},{"r":128},{"r":128}]}`, msg.StatusOK, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := busESP32(t)
			d.SetChip(0x76, []byte{0x60, 0x01})
			d.SetChip(0x3C, nil)
			got := d.Handle(cmd(id(1), "i2c.xfer", tt.args), now)
			wantAck(t, got, tt.s, tt.r)
			if tt.d != "" && string(got.D) != tt.d {
				t.Fatalf("d = %s, want %s", got.D, tt.d)
			}
		})
	}
	off := newESP32(t)
	off.SetChip(0x3C, nil)
	wantAck(t, off.Handle(cmd(id(1), "i2c.xfer", `{"a":60,"ops":[{"r":1}]}`), now), msg.StatusRejected, msg.ReasonUnsupported)
	// The bus check comes first, so bad arguments on a stopped bus are unsupported too.
	wantAck(t, off.Handle(cmd(id(2), "i2c.xfer", `{"a":7}`), now), msg.StatusRejected, msg.ReasonUnsupported)
}

// jobsOf decodes a JSON job list.
func jobsOf(t *testing.T, s string) []msg.I2CJob {
	t.Helper()
	var j []msg.I2CJob
	if err := json.Unmarshal([]byte(s), &j); err != nil {
		t.Fatal(err)
	}
	return j
}

func TestApplyI2CJobs(t *testing.T) {
	ads := `[{"j":72,"a":72,"every":1000,"ops":[{"w":"01C3E3"},{"d":2},{"w":"00"},{"r":2}]}]`
	on := msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000}
	tests := []struct {
		name    string
		bus     msg.I2CBus
		jobs    string
		jobsErr msg.Reason // reported
		running int        // jobs in the table
		busUp   bool
	}{
		{"accepted", on, ads, "", 1, true},
		{"none", on, `[]`, "", 0, true},
		{"refused, bus stays on", on, `[{"j":72,"a":72,"every":99,"ops":[{"r":2}]}]`, msg.ReasonBadPeriod, 0, true},
		{"bus refused, jobs ignored", msg.I2CBus{SDA: 21, SCL: 22, HZ: 1}, ads, "", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newESP32(t)
			want := tt.bus
			want.Jobs = jobsOf(t, tt.jobs)
			d.Apply(msg.Desired{I2C: &want})
			got := d.I2C()
			if got == nil || got.JobsErr != tt.jobsErr || got.Jobs != nil {
				t.Fatalf("I2C() = %+v, want jobs_err %q and no jobs echoed", got, tt.jobsErr)
			}
			if len(d.jobs) != tt.running || d.busUp() != tt.busUp {
				t.Fatalf("%d jobs, bus up %v; want %d, %v", len(d.jobs), d.busUp(), tt.running, tt.busUp)
			}
		})
	}
	t.Run("bus off clears the jobs", func(t *testing.T) {
		d := newESP32(t)
		d.Apply(msg.Desired{I2C: &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000, Jobs: jobsOf(t, ads)}})
		d.Apply(msg.Desired{})
		if len(d.jobs) != 0 {
			t.Fatalf("%d jobs after the bus went off, want 0", len(d.jobs))
		}
	})
}

const t0 int64 = 1795430400000 // device clock, Unix ms

func esp32Profile(t *testing.T) profiles.Profile {
	t.Helper()
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// streaming returns a device on profile p with a chip at 72 answering 7FF0 and
// the given jobs accepted.
func streaming(t *testing.T, p profiles.Profile, jobs string) *Device {
	t.Helper()
	d := New(p)
	d.SetChip(72, []byte{0x7F, 0xF0})
	d.Apply(msg.Desired{I2C: &msg.I2CBus{SDA: 21, SCL: 22, HZ: 400000, Jobs: jobsOf(t, jobs)}})
	if len(d.jobs) == 0 {
		t.Fatalf("jobs refused: %+v", d.I2C())
	}
	return d
}

// ticks calls Tick at t0 + each offset and returns the bodies sent, as JSON.
func ticks(d *Device, connected bool, offsets ...int64) []string {
	var out []string
	for _, o := range offsets {
		for _, b := range d.Tick(t0+o, connected) {
			out = append(out, string(mustJSON(b)))
		}
	}
	return out
}

func sampleCount(t *testing.T, body string) int {
	t.Helper()
	var b msg.I2CSamples
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatal(err)
	}
	return len(b.S)
}

func TestTickSendsWhenOldestIsOneSecondOld(t *testing.T) {
	d := streaming(t, esp32Profile(t), `[{"j":72,"a":72,"every":500,"ops":[{"w":"00"},{"r":2}]}]`)
	if got := ticks(d, true, 0, 250, 500); len(got) != 0 {
		t.Fatalf("sent %v before the oldest sample was 1 s old", got)
	}
	got := ticks(d, true, 1000)
	want := `{"s":[{"j":72,"t":1795430400000,"r":["7FF0"]},{"j":72,"t":1795430400500,"r":["7FF0"]},{"j":72,"t":1795430401000,"r":["7FF0"]}]}`
	if len(got) != 1 || got[0] != want {
		t.Fatalf("sent %v, want [%s]", got, want)
	}
}

func TestTickNack(t *testing.T) {
	d := streaming(t, esp32Profile(t), `[{"j":73,"a":73,"every":1000,"ops":[{"r":2}]}]`)
	got := ticks(d, true, 0, 1000)
	want := `{"s":[{"j":73,"t":1795430400000,"e":"nack"},{"j":73,"t":1795430401000,"e":"nack"}]}`
	if len(got) != 1 || got[0] != want {
		t.Fatalf("sent %v, want [%s]", got, want)
	}
}

func TestTickSendsBeforeTheEnvelopeIsFull(t *testing.T) {
	p := esp32Profile(t)
	p.Limits.MaxEnvelope = 400
	d := streaming(t, p, `[{"j":72,"a":72,"every":100,"ops":[{"r":2}]}]`)
	if got := ticks(d, true, 0, 100, 200, 300, 400, 500); len(got) != 0 {
		t.Fatalf("sent %v early", got)
	}
	got := ticks(d, true, 600)
	if len(got) != 1 || sampleCount(t, got[0]) != 6 || len(d.buf) != 1 {
		t.Fatalf("sent %v with %d left, want one batch of 6 and the 7th kept", got, len(d.buf))
	}
}

func TestTickSendsAFullBuffer(t *testing.T) {
	d := streaming(t, esp32Profile(t), `[{"j":72,"a":72,"every":100,"ops":[{"r":2}]}]`)
	d.jobs[0].Every = 10 // past the checks, to fill 16 samples in under 1 s
	var offsets []int64
	for o := int64(0); o < 150; o += 10 {
		offsets = append(offsets, o)
	}
	if got := ticks(d, true, offsets...); len(got) != 0 {
		t.Fatalf("sent %v with 15 samples", got)
	}
	got := ticks(d, true, 150)
	if len(got) != 1 || sampleCount(t, got[0]) != msg.I2CMaxSamples || len(d.buf) != 0 {
		t.Fatalf("sent %v with %d left, want one batch of 16", got, len(d.buf))
	}
}

func TestTickDropsWhileDisconnected(t *testing.T) {
	d := streaming(t, esp32Profile(t), `[{"j":72,"a":72,"every":100,"ops":[{"r":2}]}]`)
	ticks(d, true, 0)
	if got := ticks(d, false, 100); len(got) != 0 || len(d.buf) != 0 {
		t.Fatalf("sent %v, kept %d while disconnected; want none", got, len(d.buf))
	}
	got := ticks(d, true, 200, 1200)
	want := `{"s":[{"j":72,"t":1795430400200,"r":["7FF0"]},{"j":72,"t":1795430401200,"r":["7FF0"]}]}`
	if len(got) != 1 || got[0] != want {
		t.Fatalf("sent %v, want [%s]", got, want)
	}
}
