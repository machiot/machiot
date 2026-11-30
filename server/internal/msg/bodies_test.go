package msg

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestBodyDecodesHello(t *testing.T) {
	e := Envelope{T: TypeHello, B: json.RawMessage(`{"fw":"1.0.0","proto":1,"board":"esp32-devkit","caps":["gpio","adc"],"metrics":["task"],"max":4096,"reset":"power_on"}`)}
	h, err := Body[Hello](e)
	if err != nil {
		t.Fatalf("Body: %v", err)
	}
	if h.FW != "1.0.0" || h.Proto != 1 || h.Board != "esp32-devkit" || len(h.Caps) != 2 || h.Max != 4096 || h.Reset != "power_on" {
		t.Fatalf("unexpected hello: %+v", h)
	}
}

func TestBodyDecodesStats(t *testing.T) {
	e := Envelope{T: TypeStats, B: json.RawMessage(`{"tasks":[{"n":"sample_inputs","c":36000,"avg":120,"max":410,"ovr":0,"jit":35,"per":10}],"loop":{"min":80,"avg":950,"max":4200,"cpu":23},"mem":{"free":31840,"min":28012,"blk":20480,"stack":1460},"net":{"rtt":48,"clat":12,"q":0,"rc":1},"health":{"up":3600,"reset":"power_on","wdn":0,"asr":0}}`)}
	s, err := Body[Stats](e)
	if err != nil {
		t.Fatalf("Body: %v", err)
	}
	if len(s.Tasks) != 1 || s.Tasks[0].N != "sample_inputs" || s.Tasks[0].Max != 410 {
		t.Fatalf("tasks: %+v", s.Tasks)
	}
	if s.Loop == nil || s.Loop.CPU != 23 || s.Mem == nil || s.Mem.Stack != 1460 || s.Net == nil || s.Net.RTT != 48 || s.Health == nil || s.Health.Reset != "power_on" {
		t.Fatalf("groups: %+v", s)
	}
}

func TestBodyWrongShapeIsMalformed(t *testing.T) {
	_, err := Body[Cmd](Envelope{T: TypeCmd, B: json.RawMessage(`{"n":5}`)})
	if !errors.Is(err, ErrMalformed) {
		t.Fatalf("got %v, want ErrMalformed", err)
	}
}

func TestAckOmitsEmptyReasonAndData(t *testing.T) {
	e, err := WithBody(Envelope{T: TypeAck}, Ack{Ref: validID, S: StatusOK})
	if err != nil {
		t.Fatalf("WithBody: %v", err)
	}
	want := `{"ref":"` + validID + `","s":"ok"}`
	if string(e.B) != want {
		t.Fatalf("got %s, want %s", e.B, want)
	}
}

func TestPinStateFailSafeOptional(t *testing.T) {
	b, _ := json.Marshal(PinState{P: 4, M: ModeInput, V: 0})
	if string(b) != `{"p":4,"m":"input","v":0}` {
		t.Fatalf("got %s", b)
	}
	one := 1
	b, _ = json.Marshal(PinState{P: 2, M: ModeOutput, V: 1, FS: &one})
	if string(b) != `{"p":2,"m":"output","v":1,"fs":1}` {
		t.Fatalf("got %s", b)
	}
}

func TestPinStateKeysAreCaseSensitive(t *testing.T) {
	var s State
	if err := StrictUnmarshal([]byte(`{"pins":[{"P":4,"M":"output","v":1}],"config":{}}`), &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Pins) != 1 || s.Pins[0].P != 0 || s.Pins[0].M != "" || s.Pins[0].V != 1 {
		t.Fatalf("pins = %+v, want only the exact-case v decoded", s.Pins)
	}
}
