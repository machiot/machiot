package devicemodel

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

const now, exp = int64(100), int64(130)

func id(n int) string { return fmt.Sprintf("01JC6Z7Q8M2W3X4Y5Z6A7B8C%02d", n) }

func cmd(cid, name, args string) msg.Envelope {
	return msg.Envelope{V: 1, ID: cid, T: msg.TypeCmd, TS: now, Seq: 1, Exp: exp,
		B: json.RawMessage(`{"n":"` + name + `","a":` + args + `}`)}
}

func newESP32(t *testing.T) *Device {
	t.Helper()
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	return New(p)
}

func intp(v int) *int { return &v }

func wantAck(t *testing.T, got msg.Ack, s msg.Status, r msg.Reason) {
	t.Helper()
	if got.S != s || got.R != r {
		t.Fatalf("ack = %s/%s, want %s/%s", got.S, got.R, s, r)
	}
}

func wantPins(t *testing.T, d *Device, want string) {
	t.Helper()
	got, _ := json.Marshal(d.Pins())
	if string(got) != want {
		t.Fatalf("pins = %s, want %s", got, want)
	}
}

func TestPinModeOutputSetsFailSafe(t *testing.T) {
	d := newESP32(t)
	wantAck(t, d.Handle(cmd(id(1), "pin.mode", `{"p":2,"m":"output","fs":1}`), now), msg.StatusOK, "")
	wantPins(t, d, `[{"p":2,"m":"output","v":1,"fs":1}]`)
}

func TestPinModeRejections(t *testing.T) {
	tests := []struct {
		name, args string
		reason     msg.Reason
	}{
		{"reserved", `{"p":6,"m":"input"}`, msg.ReasonReservedPin},
		{"input only", `{"p":34,"m":"output"}`, msg.ReasonInputOnly},
		{"mode not allowed on pin", `{"p":4,"m":"adc"}`, msg.ReasonUnsupported},
		{"unknown mode", `{"p":4,"m":"laser"}`, msg.ReasonInvalid},
		{"missing mode", `{"p":4}`, msg.ReasonInvalid},
		{"unknown pin", `{"p":99,"m":"input"}`, msg.ReasonInvalid},
		{"failsafe on input", `{"p":2,"m":"input","fs":1}`, msg.ReasonInvalid},
		{"failsafe not 0 or 1", `{"p":2,"m":"output","fs":2}`, msg.ReasonInvalid},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newESP32(t)
			wantAck(t, d.Handle(cmd(id(i), "pin.mode", tt.args), now), msg.StatusRejected, tt.reason)
			wantPins(t, d, `[]`)
		})
	}
}

func TestPinWrite(t *testing.T) {
	d := newESP32(t)
	d.SetPin(msg.PinState{P: 2, M: msg.ModeOutput, V: 0, FS: intp(0)})
	ack := d.Handle(cmd(id(1), "pin.write", `{"p":2,"v":1}`), now)
	wantAck(t, ack, msg.StatusOK, "")
	if string(ack.D) != `{"v":1}` {
		t.Fatalf("d = %s", ack.D)
	}
	if ack.Ref != id(1) {
		t.Fatalf("ref = %s", ack.Ref)
	}
	wantPins(t, d, `[{"p":2,"m":"output","v":1,"fs":0}]`)
}

func TestPinWriteRejections(t *testing.T) {
	tests := []struct {
		name, args string
		reason     msg.Reason
	}{
		{"reserved", `{"p":6,"v":1}`, msg.ReasonReservedPin},
		{"input only", `{"p":34,"v":1}`, msg.ReasonInputOnly},
		{"not configured", `{"p":4,"v":1}`, msg.ReasonInvalid},
		{"not output mode", `{"p":13,"v":1}`, msg.ReasonInvalid},
		{"value not 0 or 1", `{"p":2,"v":2}`, msg.ReasonInvalid},
		{"missing value", `{"p":2}`, msg.ReasonInvalid},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newESP32(t)
			d.SetPin(msg.PinState{P: 2, M: msg.ModeOutput, V: 0, FS: intp(0)})
			d.SetPin(msg.PinState{P: 13, M: msg.ModeInput, V: 0})
			wantAck(t, d.Handle(cmd(id(i), "pin.write", tt.args), now), msg.StatusRejected, tt.reason)
			wantPins(t, d, `[{"p":2,"m":"output","v":0,"fs":0},{"p":13,"m":"input","v":0}]`)
		})
	}
}

func TestPinRead(t *testing.T) {
	d := newESP32(t)
	d.SetPin(msg.PinState{P: 34, M: msg.ModeADC, V: 2048})
	ack := d.Handle(cmd(id(1), "pin.read", `{"p":34}`), now)
	wantAck(t, ack, msg.StatusOK, "")
	if string(ack.D) != `{"v":2048}` {
		t.Fatalf("d = %s", ack.D)
	}
	wantAck(t, d.Handle(cmd(id(2), "pin.read", `{"p":4}`), now), msg.StatusRejected, msg.ReasonInvalid)
}

func TestUnknownCommand(t *testing.T) {
	wantAck(t, newESP32(t).Handle(cmd(id(1), "foo.bar", `{}`), now), msg.StatusRejected, msg.ReasonUnsupported)
}

func TestMalformedCommandBody(t *testing.T) {
	e := msg.Envelope{V: 1, ID: id(1), T: msg.TypeCmd, TS: now, Seq: 1, Exp: exp, B: json.RawMessage(`{"a":{}}`)}
	wantAck(t, newESP32(t).Handle(e, now), msg.StatusRejected, msg.ReasonInvalid)
}

func TestNonCommandEnvelope(t *testing.T) {
	e := msg.Envelope{V: 1, ID: id(1), T: msg.TypeTelem, TS: now, Seq: 1, B: json.RawMessage(`{}`)}
	wantAck(t, newESP32(t).Handle(e, now), msg.StatusRejected, msg.ReasonInvalid)
}

func TestExpiredCommandIsNotExecuted(t *testing.T) {
	d := newESP32(t)
	d.SetPin(msg.PinState{P: 2, M: msg.ModeOutput, V: 0, FS: intp(0)})
	wantAck(t, d.Handle(cmd(id(1), "pin.write", `{"p":2,"v":1}`), exp+1), msg.StatusExpired, "")
	wantPins(t, d, `[{"p":2,"m":"output","v":0,"fs":0}]`)
}

func TestCommandAtExpiryStillRuns(t *testing.T) {
	d := newESP32(t)
	d.SetPin(msg.PinState{P: 2, M: msg.ModeOutput, V: 0, FS: intp(0)})
	wantAck(t, d.Handle(cmd(id(1), "pin.write", `{"p":2,"v":1}`), exp), msg.StatusOK, "")
}

func TestDuplicateIDReturnsOriginalAckWithoutExecuting(t *testing.T) {
	d := newESP32(t)
	d.SetPin(msg.PinState{P: 2, M: msg.ModeOutput, V: 0, FS: intp(0)})
	first := d.Handle(cmd(id(1), "pin.write", `{"p":2,"v":1}`), now)
	d.Handle(cmd(id(2), "pin.write", `{"p":2,"v":0}`), now)
	again := d.Handle(cmd(id(1), "pin.write", `{"p":2,"v":1}`), now)
	if again.S != first.S || string(again.D) != string(first.D) {
		t.Fatalf("duplicate ack %+v differs from original %+v", again, first)
	}
	wantPins(t, d, `[{"p":2,"m":"output","v":0,"fs":0}]`)
}

func TestDedupeRingEvictsOldest(t *testing.T) {
	d := newESP32(t)
	d.SetPin(msg.PinState{P: 2, M: msg.ModeOutput, V: 0, FS: intp(0)})
	d.Handle(cmd(id(0), "pin.write", `{"p":2,"v":1}`), now)
	d.SetPin(msg.PinState{P: 2, M: msg.ModeOutput, V: 0, FS: intp(0)})
	for i := 1; i <= DedupeSize; i++ {
		d.Handle(cmd(id(i), "pin.read", `{"p":2}`), now)
	}
	d.Handle(cmd(id(0), "pin.write", `{"p":2,"v":1}`), now)
	wantPins(t, d, `[{"p":2,"m":"output","v":1,"fs":0}]`)
}

func TestPWMSet(t *testing.T) {
	d := newESP32(t)
	d.SetPin(msg.PinState{P: 2, M: msg.ModePWM, V: 0})
	ack := d.Handle(cmd(id(1), "pwm.set", `{"p":2,"duty":500,"freq":1000}`), now)
	wantAck(t, ack, msg.StatusOK, "")
	if string(ack.D) != `{"v":500}` {
		t.Fatalf("d = %s", ack.D)
	}
	wantPins(t, d, `[{"p":2,"m":"pwm","v":500}]`)
}

func TestPWMSetRejections(t *testing.T) {
	tests := []struct {
		name, args string
		reason     msg.Reason
	}{
		{"duty too high", `{"p":2,"duty":1001}`, msg.ReasonOutOfRange},
		{"duty negative", `{"p":2,"duty":-1}`, msg.ReasonOutOfRange},
		{"freq too high", `{"p":2,"duty":10,"freq":50000}`, msg.ReasonOutOfRange},
		{"freq zero", `{"p":2,"duty":10,"freq":0}`, msg.ReasonOutOfRange},
		{"missing duty", `{"p":2}`, msg.ReasonInvalid},
		{"pin not in pwm mode", `{"p":4,"duty":10}`, msg.ReasonInvalid},
		{"reserved pin", `{"p":6,"duty":10}`, msg.ReasonReservedPin},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newESP32(t)
			d.SetPin(msg.PinState{P: 2, M: msg.ModePWM, V: 0})
			d.SetPin(msg.PinState{P: 4, M: msg.ModeInput, V: 0})
			wantAck(t, d.Handle(cmd(id(i), "pwm.set", tt.args), now), msg.StatusRejected, tt.reason)
			wantPins(t, d, `[{"p":2,"m":"pwm","v":0},{"p":4,"m":"input","v":0}]`)
		})
	}
}

func TestConfigSetAccepted(t *testing.T) {
	tests := []struct{ k, v string }{
		{"inputs.debounce", `0`},
		{"events.max_rate", `50`},
		{"taskman.enabled", `false`},
		{"taskman.groups", `["task","mem"]`},
		{"taskman.overrun_alert", `1`},
		{"adc.threshold.34", `4095`},
		{"task.sample_inputs.period", `5`},
		{"task.telemetry.period", `3600000`},
		{"task.taskman.period", `30000`},
	}
	for i, tt := range tests {
		t.Run(tt.k, func(t *testing.T) {
			d := newESP32(t)
			ack := d.Handle(cmd(id(i), "config.set", `{"k":"`+tt.k+`","v":`+tt.v+`}`), now)
			wantAck(t, ack, msg.StatusOK, "")
			if string(ack.D) != `{"v":`+tt.v+`}` {
				t.Fatalf("d = %s", ack.D)
			}
			if got, ok := d.Config(tt.k); !ok || string(got) != tt.v {
				t.Fatalf("config %s = %s, %v", tt.k, got, ok)
			}
		})
	}
}

func TestConfigSetRejected(t *testing.T) {
	tests := []struct {
		name, args string
		reason     msg.Reason
	}{
		{"below min", `{"k":"task.telemetry.period","v":999}`, msg.ReasonOutOfRange},
		{"above max", `{"k":"task.telemetry.period","v":3600001}`, msg.ReasonOutOfRange},
		{"not an integer", `{"k":"task.telemetry.period","v":1.5}`, msg.ReasonInvalid},
		{"removed short key telem.period", `{"k":"telem.period","v":30}`, msg.ReasonUnsupported},
		{"removed short key inputs.period", `{"k":"inputs.period","v":10}`, msg.ReasonUnsupported},
		{"removed short key taskman.period", `{"k":"taskman.period","v":30}`, msg.ReasonUnsupported},
		{"wrong type bool", `{"k":"taskman.enabled","v":1}`, msg.ReasonInvalid},
		{"unknown metric group", `{"k":"taskman.groups","v":["cpu"]}`, msg.ReasonInvalid},
		{"repeated metric group", `{"k":"taskman.groups","v":["task","mem","task"]}`, msg.ReasonInvalid},
		{"adc threshold on non-adc pin", `{"k":"adc.threshold.4","v":10}`, msg.ReasonUnsupported},
		{"adc threshold above range", `{"k":"adc.threshold.34","v":4096}`, msg.ReasonOutOfRange},
		{"unknown task", `{"k":"task.nope.period","v":10}`, msg.ReasonUnsupported},
		{"task period below bound", `{"k":"task.sample_inputs.period","v":4}`, msg.ReasonOutOfRange},
		{"unknown key", `{"k":"foo","v":1}`, msg.ReasonUnsupported},
		{"missing key", `{"v":1}`, msg.ReasonInvalid},
		{"missing value", `{"k":"task.telemetry.period"}`, msg.ReasonInvalid},
		{"null integer value", `{"k":"inputs.debounce","v":null}`, msg.ReasonInvalid},
		{"null bool value", `{"k":"taskman.enabled","v":null}`, msg.ReasonInvalid},
		{"null list value", `{"k":"taskman.groups","v":null}`, msg.ReasonInvalid},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newESP32(t)
			wantAck(t, d.Handle(cmd(id(i), "config.set", tt.args), now), msg.StatusRejected, tt.reason)
		})
	}
}

func TestConfigSetTaskmanNeedsCapability(t *testing.T) {
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	p.Caps = []string{"gpio", "adc", "pwm", "ota"}
	d := New(p)
	wantAck(t, d.Handle(cmd(id(1), "config.set", `{"k":"taskman.overrun_alert","v":5}`), now), msg.StatusRejected, msg.ReasonUnsupported)
}

const otaArgs = `{"url":"https://example.com/fw.bin","ver":"1.1.0","size":123456,"sha256":"` +
	"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" + `","sig":"MEUCIQ"}`

func TestOTAStart(t *testing.T) {
	d := newESP32(t)
	wantAck(t, d.Handle(cmd(id(1), "ota.start", otaArgs), now), msg.StatusOK, "")
	wantAck(t, d.Handle(cmd(id(2), "ota.start", otaArgs), now), msg.StatusRejected, msg.ReasonBusy)
}

func TestOTAStartRejections(t *testing.T) {
	tests := []struct{ name, args string }{
		{"missing url", strings.Replace(otaArgs, `"url":"https://example.com/fw.bin",`, ``, 1)},
		{"zero size", strings.Replace(otaArgs, `"size":123456`, `"size":0`, 1)},
		{"short sha256", strings.Replace(otaArgs, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", "abc", 1)},
		{"non-hex sha256", strings.Replace(otaArgs, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", strings.Repeat("z", 64), 1)},
		{"empty sig", strings.Replace(otaArgs, `"sig":"MEUCIQ"`, `"sig":""`, 1)},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantAck(t, newESP32(t).Handle(cmd(id(i), "ota.start", tt.args), now), msg.StatusRejected, msg.ReasonInvalid)
		})
	}
}

func TestOTAStartNeedsCapability(t *testing.T) {
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	p.Caps = []string{"gpio"}
	wantAck(t, New(p).Handle(cmd(id(1), "ota.start", otaArgs), now), msg.StatusRejected, msg.ReasonUnsupported)
}

func TestRebootAndPing(t *testing.T) {
	d := newESP32(t)
	wantAck(t, d.Handle(cmd(id(1), "reboot", `{}`), now), msg.StatusOK, "")
	wantAck(t, d.Handle(cmd(id(2), "ping", `{}`), now), msg.StatusOK, "")
}

func TestArgumentKeysAreCaseSensitive(t *testing.T) {
	d := newESP32(t)
	wantAck(t, d.Handle(cmd(id(1), "pin.mode", `{"P":2,"m":"output"}`), now), msg.StatusRejected, msg.ReasonInvalid)
	wantAck(t, d.Handle(cmd(id(2), "pin.mode", `{"p":2,"M":"output"}`), now), msg.StatusRejected, msg.ReasonInvalid)
	wantPins(t, d, `[]`)
}

func TestApplyDesired(t *testing.T) {
	d := newESP32(t)
	d.Apply(msg.Desired{
		Pins: []msg.PinState{
			{P: 2, M: msg.ModeOutput, V: 1, FS: intp(0)},
			{P: 6, M: msg.ModeOutput, V: 1}, // reserved: skipped
			{P: 5, M: msg.ModePWM, V: 250},
			{P: 34, M: msg.ModeADC},
		},
		Config: map[string]json.RawMessage{"inputs.debounce": json.RawMessage(`50`), "no.such.key": json.RawMessage(`1`)},
	})
	wantPins(t, d, `[{"p":2,"m":"output","v":1,"fs":0},{"p":5,"m":"pwm","v":250},{"p":34,"m":"adc","v":0}]`)
	if v, ok := d.Config("inputs.debounce"); !ok || string(v) != "50" {
		t.Fatalf("inputs.debounce = %s, %v", v, ok)
	}
	if _, ok := d.Config("no.such.key"); ok {
		t.Fatal("unknown config key applied")
	}
}

func TestFailSafe(t *testing.T) {
	d := newESP32(t)
	d.SetPin(msg.PinState{P: 2, M: msg.ModeOutput, V: 1, FS: intp(0)})
	d.SetPin(msg.PinState{P: 4, M: msg.ModeOutput, V: 0, FS: intp(1)})
	d.SetPin(msg.PinState{P: 5, M: msg.ModeOutput, V: 1})
	d.SetPin(msg.PinState{P: 18, M: msg.ModeInput, V: 1})
	d.FailSafe()
	wantPins(t, d, `[{"p":2,"m":"output","v":0,"fs":0},{"p":4,"m":"output","v":1,"fs":1},{"p":5,"m":"output","v":0},{"p":18,"m":"input","v":1}]`)
}

func TestSnapshot(t *testing.T) {
	d := newESP32(t)
	if b, _ := json.Marshal(d.Snapshot()); string(b) != `{"pins":[],"config":{}}` {
		t.Fatalf("empty snapshot = %s", b)
	}
	d.SetPin(msg.PinState{P: 2, M: msg.ModeOutput, V: 1})
	wantAck(t, d.Handle(cmd(id(1), "config.set", `{"k":"inputs.debounce","v":40}`), now), msg.StatusOK, "")
	s := d.Snapshot()
	s.Config["inputs.debounce"] = json.RawMessage(`99`)
	if v, _ := d.Config("inputs.debounce"); string(v) != "40" {
		t.Fatal("Snapshot must return a copy of the config")
	}
	if b, _ := json.Marshal(d.Snapshot()); string(b) != `{"pins":[{"p":2,"m":"output","v":1}],"config":{"inputs.debounce":40}}` {
		t.Fatalf("snapshot = %s", b)
	}
}
