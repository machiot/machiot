package loops

import (
	"encoding/json"
	"testing"
)

func TestParseGraph(t *testing.T) {
	g, err := ParseGraph([]byte(`{"nodes":[{"id":"a","type":"DIN","params":{"pin":4},"label":"door","x":10,"y":20.5}],"wires":[{"from":"a","to":"b","port":0}]}`))
	if err != nil {
		t.Fatal(err)
	}
	n := g.Nodes[0]
	if n.ID != "a" || n.Type != "DIN" || string(n.Params["pin"]) != "4" || n.Label != "door" || n.Y != 20.5 {
		t.Fatalf("node = %+v", n)
	}
	if g.Wires[0] != (Wire{From: "a", To: "b", Port: 0}) {
		t.Fatalf("wire = %+v", g.Wires[0])
	}
}

func TestParseGraphStrict(t *testing.T) {
	for _, raw := range []string{
		`{"nodes":[],"wire":[]}`,                           // unknown top-level key
		`{"nodes":[{"ID":"a","type":"CONST"}],"wires":[]}`, // keys are case-sensitive
		`{"nodes":[],"wires":[{"from":"a","to":"b","port":0,"kind":1}]}`,
		`{"nodes":[{"id":"a","type":"CONST","colour":"red"}],"wires":[]}`,
	} {
		if _, err := ParseGraph([]byte(raw)); err == nil {
			t.Errorf("ParseGraph(%s) = nil error", raw)
		}
	}
}

func TestSourceStrict(t *testing.T) {
	var s Source
	if err := json.Unmarshal([]byte(`{"device":"d","pin":4}`), &s); err != nil || s.Device != "d" || s.Pin == nil || *s.Pin != 4 {
		t.Fatalf("s = %+v, %v", s, err)
	}
	if json.Unmarshal([]byte(`{"device":"d","Emit":"n1"}`), &s) == nil {
		t.Fatal("Source accepted a mis-cased key")
	}
}

func TestErrors(t *testing.T) {
	es := Errors{{Reason: "invalid", Msg: "a loop needs at least one node"}, {Node: "b", Reason: "input_only", Msg: "pin 34 cannot be output"}}
	if got, want := es.Error(), "a loop needs at least one node; node b: pin 34 cannot be output"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	b, _ := json.Marshal(es)
	if want := `[{"reason":"invalid","msg":"a loop needs at least one node"},{"node":"b","reason":"input_only","msg":"pin 34 cannot be output"}]`; string(b) != want {
		t.Fatalf("json = %s", b)
	}
}
