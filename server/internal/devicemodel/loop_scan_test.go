package devicemodel

import (
	"testing"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/loops"
)

func TestScanFollowsInput(t *testing.T) {
	prof, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	g, err := loops.ParseGraph([]byte(`{"nodes":[
		{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":1}},
		{"id":"door","type":"DIN","params":{"pin":4}}],
		"wires":[{"from":"door","to":"lamp","port":0}]}`))
	if err != nil {
		t.Fatal(err)
	}
	c, err := loops.Compile(g, prof)
	if err != nil {
		t.Fatal(err)
	}
	d := New(prof)
	if _, ok := d.Scan(0); ok {
		t.Fatal("scanned without a loop")
	}
	if err := d.SetLoop(c.Nodes); err != nil {
		t.Fatal(err)
	}
	if d.SetInput(2, 1) {
		t.Fatal("SetInput on the DOUT pin")
	}
	if !d.SetInput(4, 1) || d.SetInput(4, 1) {
		t.Fatal("SetInput must report only a change")
	}
	if _, ok := d.Scan(50); !ok || d.pins[2].V != 1 {
		t.Fatalf("pin 2 = %d after a scan, want 1", d.pins[2].V)
	}
	d.Unlink() // no REMOTE: harmless
}

func TestSetInputRecordsEdges(t *testing.T) {
	prof, _ := profiles.Load("esp32-devkit")
	d := New(prof)
	edge := loopfmt.Node{Op: loopfmt.OpTEdge}
	edge.P[0] = 4
	thresh := loopfmt.Node{Op: loopfmt.OpTThresh}
	thresh.P[0], thresh.P[1] = 4, 3
	d.nodes = []loopfmt.Node{edge, thresh}
	d.SetInput(4, 5)
	if d.fired[0] != loopfmt.FiredUp || d.fired[1] != loopfmt.FiredUp {
		t.Fatalf("fired %v after 0 to 5", d.fired)
	}
	d.fired = nil
	d.SetInput(4, 0)
	if d.fired[0] != loopfmt.FiredDown || d.fired[1] != loopfmt.FiredDown {
		t.Fatalf("fired %v after 5 to 0", d.fired)
	}
}
