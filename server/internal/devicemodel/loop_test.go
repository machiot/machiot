package devicemodel

import (
	"fmt"
	"os"
	"testing"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

func profile(t *testing.T, board string) profiles.Profile {
	t.Helper()
	p, err := profiles.Load(board)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// deviceLoop is the device-loop.json nodes: the loop a loop build runs in these tests.
func deviceLoop(t *testing.T) []loopfmt.Node {
	t.Helper()
	raw, err := os.ReadFile("../../../spec/loop/device-loop.json")
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := loopfmt.ParseNodes(raw)
	if err != nil {
		t.Fatal(err)
	}
	return nodes
}

func loopDevice(t *testing.T) *Device {
	t.Helper()
	d := New(profile(t, "esp32-devkit"))
	if err := d.SetLoop(deviceLoop(t)); err != nil {
		t.Fatal(err)
	}
	return d
}

// run handles one command with a fresh ID (Handle dedupes by ID).
var runSeq int

func run(d *Device, name, args string) msg.Ack {
	runSeq++
	return d.Handle(cmd(id(runSeq), name, args), now)
}

func pinV(d *Device, p int) int {
	for _, s := range d.Pins() {
		if s.P == p {
			return s.V
		}
	}
	return -1
}

func TestDirectBuildHasNoLoop(t *testing.T) {
	d := New(profile(t, "esp32-devkit"))
	if d.Loop() != nil {
		t.Fatal("a direct build reports a loop")
	}
	if a := run(d, "loop.run", `{}`); a.R != msg.ReasonUnsupported {
		t.Fatalf("loop.run on a direct build: %+v", a)
	}
}

func TestSetLoop(t *testing.T) {
	d := loopDevice(t)
	h := d.Loop()
	_, id, _ := loopfmt.Generate(loopfmt.Program{Nodes: deviceLoop(t), Namespace: "iot::loop::gen"})
	if h == nil || h.ID != fmt.Sprintf("%08x", id) || h.State != msg.LoopRun {
		t.Fatalf("hello loop = %+v", h)
	}
	if got := pinsJSON(d.Pins()); got != `[{"p":2,"m":"output","v":0,"fs":1},{"p":4,"m":"input","v":0}]` {
		t.Fatalf("pins = %s", got)
	}
	bad := New(profile(t, "esp32-devkit"))
	if err := bad.SetLoop([]loopfmt.Node{{Op: loopfmt.OpDout, In: [3]uint8{loopfmt.Unused, loopfmt.Unused, loopfmt.Unused}, P: [2]int32{34, 0}}}); err == nil {
		t.Fatal("SetLoop took a DOUT on input-only pin 34")
	}
}

func TestStopAndRun(t *testing.T) {
	d := loopDevice(t)
	if a := run(d, "loop.stop", `{}`); a.S != msg.StatusOK {
		t.Fatalf("loop.stop: %+v", a)
	}
	if d.Loop().State != msg.LoopStop || pinV(d, 2) != 1 {
		t.Fatalf("after stop: %+v, pin 2 = %d", d.Loop(), pinV(d, 2))
	}
	if _, ok := d.Scan(0); ok {
		t.Fatal("a stopped loop scans")
	}
	if a := run(d, "loop.run", `{}`); a.S != msg.StatusOK || d.Loop().State != msg.LoopRun || pinV(d, 2) != 0 {
		t.Fatalf("loop.run: %+v, %+v", a, d.Loop())
	}
}

func TestLoopBuildHasNoPinCommands(t *testing.T) {
	d := loopDevice(t)
	for _, c := range []struct{ n, a string }{{"pin.write", `{"p":5,"v":1}`}, {"pin.mode", `{"p":5,"m":"output"}`}, {"pwm.set", `{"p":5,"d":10}`}} {
		if a := run(d, c.n, c.a); a.R != msg.ReasonUnsupported {
			t.Errorf("%s on a loop build: %+v", c.n, a)
		}
	}
}

func TestParamAndIn(t *testing.T) {
	d := loopDevice(t)
	if a := run(d, "loop.param", `{"i":0,"v":101}`); a.R != msg.ReasonOutOfRange {
		t.Fatalf("param above max: %+v", a)
	}
	if a := run(d, "loop.param", `{"i":0,"v":55}`); a.S != msg.StatusOK {
		t.Fatalf("param: %+v", a)
	}
	if a := run(d, "loop.in", `{"i":1,"v":3,"ok":1}`); a.R != msg.ReasonOutOfRange {
		t.Fatalf("in on a missing REMOTE: %+v", a)
	}
}

func TestApplyDesiredLoop(t *testing.T) {
	d := loopDevice(t)
	d.applyLoop(&msg.LoopDesired{Run: false})
	if d.Loop().State != msg.LoopStop {
		t.Fatal("run false did not stop")
	}
	d.applyLoop(&msg.LoopDesired{Run: true, Params: []int32{55}})
	if d.Loop().State != msg.LoopRun {
		t.Fatal("run true did not start")
	}
	d.Scan(0)
	if tm := d.LoopTelem(); len(tm) != 1 || tm[0].V != 55 {
		t.Fatalf("telem = %+v", tm)
	}
	d.applyLoop(&msg.LoopDesired{Run: true}) // already running: no restart, 55 stays
	d.Scan(50)
	if tm := d.LoopTelem(); tm[0].V != 55 {
		t.Fatalf("a running loop restarted: %+v", tm)
	}
}

func TestTaskLoopPeriodBounds(t *testing.T) {
	d := newESP32(t)
	wantAck(t, d.Handle(cmd(id(1), "config.set", `{"k":"task.loop.period","v":9}`), now), msg.StatusRejected, msg.ReasonOutOfRange)
	wantAck(t, d.Handle(cmd(id(2), "config.set", `{"k":"task.loop.period","v":1001}`), now), msg.StatusRejected, msg.ReasonOutOfRange)
	wantAck(t, d.Handle(cmd(id(3), "config.set", `{"k":"task.loop.period","v":1000}`), now), msg.StatusOK, "")
}

func TestForcePressesALoopInput(t *testing.T) {
	d := loopDevice(t)
	if a := run(d, "loop.force", `{"p":4,"v":1}`); a.S != msg.StatusOK || pinV(d, 4) != 1 {
		t.Fatalf("force: %+v, pin 4 = %d", a, pinV(d, 4))
	}
	if d.SetInput(4, 0); pinV(d, 4) != 1 {
		t.Fatal("the sensor moved a forced pin")
	}
	if a := run(d, "loop.force", `{"p":4,"v":2}`); a.R != msg.ReasonOutOfRange {
		t.Fatalf("2 on a digital input: %+v", a)
	}
	if a := run(d, "loop.force", `{"p":2,"v":1}`); a.R != msg.ReasonOutOfRange {
		t.Fatalf("force an output: %+v", a)
	}
	if a := run(d, "loop.force", `{"p":4}`); a.S != msg.StatusOK || pinV(d, 4) != 0 {
		t.Fatalf("release: %+v, pin 4 = %d", a, pinV(d, 4))
	}
	run(d, "loop.force", `{"p":4,"v":1}`)
	if d.Unlink(); pinV(d, 4) != 0 {
		t.Fatal("link loss kept the press")
	}
}
