package msg

import (
	"encoding/json"
	"testing"
)

func TestLoopFieldsEncode(t *testing.T) {
	node := 3
	tests := []struct {
		name string
		v    any
		want string
	}{
		{"desired without loop", Desired{}, `{"pins":[],"config":{}}`},
		{"desired loop, no params", Desired{Loop: &LoopDesired{Run: true}},
			`{"pins":[],"config":{},"loop":{"run":true,"params":[]}}`},
		{"desired loop params", Desired{Loop: &LoopDesired{Run: false, Params: []int32{22, 5}}},
			`{"pins":[],"config":{},"loop":{"run":false,"params":[22,5]}}`},
		{"hello loop run", LoopHello{ID: "9f3a1c2e", State: LoopRun}, `{"id":"9f3a1c2e","state":"run"}`},
		{"hello loop fault", LoopHello{ID: "9f3a1c2e", State: LoopFault, R: "budget"},
			`{"id":"9f3a1c2e","state":"fault","r":"budget"}`},
		{"pin event unchanged", Event{P: 13, V: 1, K: "change"}, `{"p":13,"v":1,"k":"change"}`},
		{"loop event", Event{N: &node, V: 7, K: "loop"}, `{"p":0,"v":7,"k":"loop","n":3}`},
		{"loop fault", Event{K: "loop_fault", R: "overrun"}, `{"p":0,"v":0,"k":"loop_fault","r":"overrun"}`},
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

func TestHelloLoopDecode(t *testing.T) {
	var h Hello
	if err := json.Unmarshal([]byte(`{"fw":"1","proto":1,"board":"b","caps":["loop"],"metrics":[],"max":4096,"reset":"power_on","up":0,"loop":{"id":"5c32407c","state":"run"}}`), &h); err != nil {
		t.Fatal(err)
	}
	if h.Loop == nil || *h.Loop != (LoopHello{ID: "5c32407c", State: LoopRun}) {
		t.Fatalf("Loop = %+v", h.Loop)
	}
	var f LoopHello
	if err := json.Unmarshal([]byte(`{"id":"5c32407c","state":"fault","r":"budget"}`), &f); err != nil || f.R != "budget" {
		t.Fatalf("fault = %+v, %v; want R budget", f, err)
	}
	// Keys are case-sensitive (protocol §2): "ID" is not "id", so it is an unknown key.
	var odd LoopHello
	if err := json.Unmarshal([]byte(`{"ID":"x","state":"run"}`), &odd); err == nil {
		t.Fatalf("odd = %+v; want an unknown-key error", odd)
	}
	// A VM build sends mode/st; it decodes so machiotd can show "redeploy needed".
	var old LoopHello
	if err := json.Unmarshal([]byte(`{"id":"x","mode":"loop","st":"run"}`), &old); err != nil || old.Mode != "loop" || old.St != "run" || old.State != "" {
		t.Fatalf("old = %+v, %v; want Mode loop, St run, no State", old, err)
	}
}

func TestDesiredLoopDecode(t *testing.T) {
	var d Desired
	if err := json.Unmarshal([]byte(`{"pins":[],"config":{},"loop":{"run":true,"params":[22,5]}}`), &d); err != nil {
		t.Fatal(err)
	}
	if d.Loop == nil || !d.Loop.Run || len(d.Loop.Params) != 2 || d.Loop.Params[1] != 5 {
		t.Fatalf("Loop = %+v", d.Loop)
	}
	var old Desired
	if err := json.Unmarshal([]byte(`{"pins":[],"config":{},"loop":{"run":true,"params":[1],"mode":"loop"}}`), &old); err == nil {
		t.Fatal("desired with mode decoded")
	}
}

func TestLoopEventDecode(t *testing.T) {
	var e Event
	if err := json.Unmarshal([]byte(`{"k":"loop","n":2,"v":9}`), &e); err != nil {
		t.Fatal(err)
	}
	if e.K != "loop" || e.N == nil || *e.N != 2 || e.V != 9 {
		t.Fatalf("event = %+v", e)
	}
}
