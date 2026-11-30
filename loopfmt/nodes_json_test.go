package loopfmt

import (
	"os"
	"testing"

	"github.com/machiot/machiot/profiles"
)

func TestParseNodes(t *testing.T) {
	nodes, err := ParseNodes([]byte(`{"name":"x","board":"b","nodes":[
		{"op":"DIN","flags":1,"p":[4]},
		{"op":"PARAM","p":[40,[0,100]]},
		{"op":"DOUT","in":[0],"p":[2,1]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []Node{
		{Op: OpDin, Flags: 1, In: [3]uint8{Unused, Unused, Unused}, P: [2]int32{4, 0}},
		{Op: OpParam, In: [3]uint8{Unused, Unused, Unused}, P: [2]int32{40, Pack16(0, 100)}},
		{Op: OpDout, In: [3]uint8{0, Unused, Unused}, P: [2]int32{2, 1}},
	}
	if len(nodes) != len(want) {
		t.Fatalf("%d nodes, want %d", len(nodes), len(want))
	}
	for i := range want {
		if nodes[i] != want[i] {
			t.Errorf("node %d = %+v, want %+v", i, nodes[i], want[i])
		}
	}
	for _, bad := range []string{
		`{"nodes":[{"op":"NOPE"}]}`,
		`{"nodes":[{"op":"DIN","in":[0,0,0,0]}]}`,
		`{"nodes":[{"op":"DIN","p":[1,2,3]}]}`,
		`{"nodes":[{"op":"DIN","p":["x"]}]}`,
		`{"nodes":[]}`,
		`not json`,
	} {
		if _, err := ParseNodes([]byte(bad)); err == nil {
			t.Errorf("ParseNodes(%s) = nil error", bad)
		}
	}
}

func TestDeviceLoopValidates(t *testing.T) {
	raw, err := os.ReadFile("../spec/loop/device-loop.json")
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := ParseNodes(raw)
	if err != nil {
		t.Fatal(err)
	}
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(nodes, p); err != nil {
		t.Fatal(err)
	}
}
