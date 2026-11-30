package msg

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStrictUnmarshalIgnoresKeysThatDifferInCase(t *testing.T) {
	var a struct {
		P *int `json:"p"`
		V *int `json:"v"`
	}
	if err := StrictUnmarshal([]byte(`{"P":4,"v":1,"extra":2}`), &a); err != nil {
		t.Fatal(err)
	}
	if a.P != nil {
		t.Errorf(`"P" filled field p with %d`, *a.P)
	}
	if a.V == nil || *a.V != 1 {
		t.Errorf("v = %v, want 1", a.V)
	}
}

func TestStrictUnmarshalErrors(t *testing.T) {
	var a struct {
		P int `json:"p"`
	}
	for _, in := range []string{`[1]`, `{"p":"x"}`, `{`} {
		if err := StrictUnmarshal([]byte(in), &a); err == nil {
			t.Errorf("%s: want error", in)
		}
	}
	var m map[string]int
	if err := StrictUnmarshal([]byte(`{"A":1}`), &m); err != nil || m["A"] != 1 {
		t.Errorf("non-struct targets decode normally: %v %v", m, err)
	}
}

func TestBodyIsCaseSensitive(t *testing.T) {
	e := Envelope{V: 1, T: TypeCmd, B: json.RawMessage(`{"N":"ping","a":{}}`)}
	c, err := Body[Cmd](e)
	if err != nil {
		t.Fatal(err)
	}
	if c.N != "" {
		t.Fatalf(`"N" filled n with %q`, c.N)
	}
}

func TestDesiredAndStateNeverEncodeNull(t *testing.T) {
	for _, v := range []any{Desired{}, State{}} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != `{"pins":[],"config":{}}` {
			t.Errorf("%T encodes as %s", v, b)
		}
	}
	b, _ := json.Marshal(HelloReply{Time: 1, Proto: 1})
	if !strings.Contains(string(b), `"desired":{"pins":[],"config":{}}`) {
		t.Errorf("hello reply encodes as %s", b)
	}
	b, _ = json.Marshal(State{Pins: []PinState{{P: 2, M: ModeOutput, V: 1}}})
	if string(b) != `{"pins":[{"p":2,"m":"output","v":1}],"config":{}}` {
		t.Errorf("state encodes as %s", b)
	}
}

func TestStrictUnmarshalRejectRejectsUnknownAndMisCasedKeys(t *testing.T) {
	var a struct {
		P *int `json:"p"`
		V *int `json:"v"`
	}
	for _, in := range []string{`{"p":1,"extra":2}`, `{"P":1}`, `{"p":1,"V":2}`} {
		if err := StrictUnmarshalReject([]byte(in), &a); err == nil {
			t.Errorf("%s: want error", in)
		}
	}
	if err := StrictUnmarshalReject([]byte(`{"p":4,"v":1}`), &a); err != nil {
		t.Fatal(err)
	}
	if a.P == nil || *a.P != 4 || a.V == nil || *a.V != 1 {
		t.Errorf("exact keys not decoded: %+v", a)
	}
	var m map[string]int
	if err := StrictUnmarshalReject([]byte(`{"A":1}`), &m); err != nil || m["A"] != 1 {
		t.Errorf("non-struct targets decode normally: %v %v", m, err)
	}
}
