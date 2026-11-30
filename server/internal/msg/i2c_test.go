package msg

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestI2CInDesiredAndState(t *testing.T) {
	bus := &I2CBus{SDA: 21, SCL: 22, HZ: 400000}
	tests := []struct {
		name string
		v    any
		want string
	}{
		{"desired bus off", Desired{}, `{"pins":[],"config":{}}`},
		{"desired bus on", Desired{I2C: bus}, `{"pins":[],"config":{},"i2c":{"sda":21,"scl":22,"hz":400000}}`},
		{"state refused", State{I2C: &I2CBus{SDA: 21, SCL: 22, HZ: 1, Err: ReasonInvalid}},
			`{"pins":[],"config":{},"i2c":{"sda":21,"scl":22,"hz":1,"err":"invalid"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := json.Marshal(tt.v)
			if err != nil || string(b) != tt.want {
				t.Fatalf("Marshal = %s, %v; want %s", b, err, tt.want)
			}
		})
	}
}

func TestI2CBusDecodeIsStrict(t *testing.T) {
	var s State
	if err := json.Unmarshal([]byte(`{"pins":[],"config":{},"i2c":{"sda":21,"scl":22,"hz":100000}}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.I2C == nil || !reflect.DeepEqual(*s.I2C, I2CBus{SDA: 21, SCL: 22, HZ: 100000}) {
		t.Fatalf("I2C = %+v", s.I2C)
	}
	// StrictUnmarshal drops keys that differ only in case (protocol §2), so
	// "SDA" is not read as "sda".
	var odd State
	if err := json.Unmarshal([]byte(`{"pins":[],"config":{},"i2c":{"SDA":21,"scl":22,"hz":100000}}`), &odd); err != nil {
		t.Fatal(err)
	}
	if odd.I2C == nil || odd.I2C.SDA != 0 {
		t.Fatalf("I2C = %+v, want SDA 0 (the key \"SDA\" ignored)", odd.I2C)
	}
}

func TestI2CXferCheck(t *testing.T) {
	tests := []struct {
		name, args string
		ok         bool
	}{
		{"register read", `{"a":118,"ops":[{"w":"d0"},{"r":1}]}`, true},
		{"upper-case hex", `{"a":60,"ops":[{"w":"00AE"}]}`, true},
		{"reads of exactly 512", `{"a":60,"ops":[{"r":128},{"r":128},{"r":128},{"r":128}]}`, true},
		{"address too low", `{"a":7,"ops":[{"r":1}]}`, false},
		{"address too high", `{"a":120,"ops":[{"r":1}]}`, false},
		{"no address", `{"ops":[{"r":1}]}`, false},
		{"no ops", `{"a":60,"ops":[]}`, false},
		{"17 ops", `{"a":60,"ops":[` + strings.Repeat(`{"r":1},`, 16) + `{"r":1}]}`, false},
		{"op with both", `{"a":60,"ops":[{"w":"00","r":1}]}`, false},
		{"op with neither", `{"a":60,"ops":[{}]}`, false},
		{"op key in capitals", `{"a":60,"ops":[{"W":"00"}]}`, false},
		{"odd hex", `{"a":60,"ops":[{"w":"0AE"}]}`, false},
		{"hex with a space", `{"a":60,"ops":[{"w":"00 AE"}]}`, false},
		{"empty write", `{"a":60,"ops":[{"w":""}]}`, false},
		{"write over max_xfer", `{"a":60,"ops":[{"w":"` + strings.Repeat("00", 129) + `"}]}`, false},
		{"read zero", `{"a":60,"ops":[{"r":0}]}`, false},
		{"read over max_xfer", `{"a":60,"ops":[{"r":129}]}`, false},
		{"wait in a command", `{"a":60,"ops":[{"d":2},{"r":1}]}`, false},
		{"reads over 512", `{"a":60,"ops":[{"r":128},{"r":128},{"r":128},{"r":128},{"r":1}]}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var x I2CXfer
			if err := StrictUnmarshal([]byte(tt.args), &x); err != nil {
				t.Fatal(err)
			}
			if err := x.Check(128); (err == nil) != tt.ok {
				t.Fatalf("Check(128) = %v, want ok %v", err, tt.ok)
			}
		})
	}
	var x I2CXfer
	_ = StrictUnmarshal([]byte(`{"a":60,"ops":[{"r":1},{"w":"0"}]}`), &x)
	if err := x.Check(128); err == nil || !strings.Contains(err.Error(), "op 1") {
		t.Fatalf("Check = %v, want it to name op 1", err)
	}
}

func TestI2CJobsWire(t *testing.T) {
	desired := `{"pins":[],"config":{},"i2c":{"sda":21,"scl":22,"hz":400000,"jobs":[{"j":72,"a":72,"every":1000,"ops":[{"w":"01C3E3"},{"d":2},{"w":"00"},{"r":2}]}]}}`
	var d Desired
	if err := json.Unmarshal([]byte(desired), &d); err != nil {
		t.Fatal(err)
	}
	if d.I2C == nil || len(d.I2C.Jobs) != 1 || *d.I2C.Jobs[0].Ops[1].D != 2 {
		t.Fatalf("I2C = %+v, want one job with a d of 2", d.I2C)
	}
	if b, err := json.Marshal(d); err != nil || string(b) != desired {
		t.Fatalf("Marshal = %s, %v; want %s", b, err, desired)
	}
	refused := State{I2C: &I2CBus{SDA: 21, SCL: 22, HZ: 400000, JobsErr: ReasonBadPeriod}}
	want := `{"pins":[],"config":{},"i2c":{"sda":21,"scl":22,"hz":400000,"jobs_err":"bad_period"}}`
	if b, err := json.Marshal(refused); err != nil || string(b) != want {
		t.Fatalf("Marshal = %s, %v; want %s", b, err, want)
	}
}

func TestI2CSamplesWire(t *testing.T) {
	v := I2CSamples{S: []I2CSample{
		{J: 72, T: 1795430400123, R: []string{"7FF0", "4000"}},
		{J: 72, T: 1795430400223, E: ReasonNack},
	}}
	want := `{"s":[{"j":72,"t":1795430400123,"r":["7FF0","4000"]},{"j":72,"t":1795430400223,"e":"nack"}]}`
	e, err := WithBody(Envelope{T: TypeI2C}, v)
	if err != nil || string(e.B) != want {
		t.Fatalf("body = %s, %v; want %s", e.B, err, want)
	}
	got, err := Body[I2CSamples](e)
	if err != nil || !reflect.DeepEqual(got, v) {
		t.Fatalf("Body = %+v, %v; want %+v", got, err, v)
	}
	var odd I2CSample
	if err := json.Unmarshal([]byte(`{"J":72,"t":1}`), &odd); err != nil || odd.J != 0 {
		t.Fatalf("sample = %+v, %v; want the key \"J\" ignored", odd, err)
	}
}

func TestCheckJobs(t *testing.T) {
	job := func(every int, ops string) string {
		return fmt.Sprintf(`{"j":72,"a":72,"every":%d,"ops":%s}`, every, ops)
	}
	list := func(jobs ...string) string { return "[" + strings.Join(jobs, ",") + "]" }
	ads := `[{"w":"01C3E3"},{"d":2},{"w":"00"},{"r":2}]`
	read := `[{"r":2}]`
	w64 := "[" + strings.Repeat(`{"w":"0102030405060708"},`, 7) + `{"w":"0102030405060708"}]` // 64 write bytes
	tests := []struct {
		name, jobs string
		want       Reason
	}{
		{"no jobs", `[]`, ""},
		{"one ADS1115 channel", list(job(1000, ads)), ""},
		{"four jobs at 400 ms is exactly 10 runs/s", list(job(400, read), job(400, read), job(400, read), job(400, read)), ""},
		{"three jobs at 300 ms", list(job(300, read), job(300, read), job(300, read)), ""},
		{"period 100", list(job(100, read)), ""},
		{"period 60000", list(job(60000, read)), ""},
		{"16 ops", list(job(1000, "["+strings.Repeat(`{"w":"00"},`, 15)+`{"r":1}]`)), ""},
		{"waits of 50 ms", list(job(1000, `[{"d":25},{"d":25},{"r":1}]`)), ""},
		{"reads of 16 bytes", list(job(1000, `[{"r":8},{"r":8}]`)), ""},
		{"five jobs", list(job(1000, read), job(1000, read), job(1000, read), job(1000, read), job(1000, read)), ReasonTooManyJobs},
		{"period 99", list(job(99, read)), ReasonBadPeriod},
		{"period 60001", list(job(60001, read)), ReasonBadPeriod},
		{"17 ops", list(job(1000, "["+strings.Repeat(`{"w":"00"},`, 16)+`{"r":1}]`)), ReasonTooManyOps},
		{"no ops", list(job(1000, `[]`)), ReasonBadOp},
		{"op with w and d", list(job(1000, `[{"w":"00","d":2}]`)), ReasonBadOp},
		{"op with nothing", list(job(1000, `[{}]`)), ReasonBadOp},
		{"wait of 0", list(job(1000, `[{"d":0},{"r":1}]`)), ReasonBadOp},
		{"read of 0", list(job(1000, `[{"r":0}]`)), ReasonBadOp},
		{"odd hex", list(job(1000, `[{"w":"0AE"},{"r":1}]`)), ReasonBadOp},
		{"write over max_xfer", list(job(1000, `[{"w":"`+strings.Repeat("00", 129)+`"}]`)), ReasonBadOp},
		{"address 7", `[{"j":72,"a":7,"every":1000,"ops":[{"r":1}]}]`, ReasonBadOp},
		{"job id 256", `[{"j":256,"a":72,"every":1000,"ops":[{"r":1}]}]`, ReasonBadOp},
		{"waits of 51 ms", list(job(1000, `[{"d":25},{"d":26},{"r":1}]`)), ReasonWaitTooLong},
		{"one wait of 51 ms", list(job(1000, `[{"d":51},{"r":1}]`)), ReasonWaitTooLong},
		{"reads of 17 bytes", list(job(1000, `[{"r":16},{"r":1}]`)), ReasonReadTooBig},
		{"one read of 17 bytes", list(job(1000, `[{"r":17}]`)), ReasonReadTooBig},
		{"two jobs at 100 ms", list(job(100, read), job(100, read)), ReasonRateTooHigh},
		{"128 write bytes over two jobs", list(job(1000, w64), job(1000, w64)), ""},
		{"129 write bytes over three jobs", list(job(1000, w64), job(1000, w64), job(1000, `[{"w":"09"}]`)), ReasonBadOp},
		{"the write pool fails at its op, before a later bad read", list(job(1000, w64), job(1000, w64), job(1000, `[{"w":"09"},{"r":17}]`)), ReasonBadOp},
		{"a bad period wins over the rate", list(job(100, read), job(99, read)), ReasonBadPeriod},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var jobs []I2CJob
			if err := json.Unmarshal([]byte(tt.jobs), &jobs); err != nil {
				t.Fatal(err)
			}
			if got := CheckJobs(jobs, 128); got != tt.want {
				t.Fatalf("CheckJobs = %q, want %q", got, tt.want)
			}
		})
	}
}
