package devicemodel

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/server/internal/msg"
)

var directOnly = map[string]bool{"pin.write": true, "pin.mode": true, "pwm.set": true}

func (d *Device) SetLoop(nodes []loopfmt.Node) error {
	if !d.prof.HasCap("loop") {
		return fmt.Errorf("devicemodel: board %s has no loop capability", d.prof.ID)
	}
	if err := loopfmt.Validate(nodes, d.prof); err != nil {
		return err
	}
	_, id, err := loopfmt.Generate(loopfmt.Program{Nodes: nodes, Namespace: "iot::loop::gen"})
	if err != nil {
		return err
	}
	d.nodes, d.loopID = slices.Clone(nodes), id
	d.startLoop()
	return nil
}

func (d *Device) Loop() *msg.LoopHello {
	if d.nodes == nil {
		return nil
	}
	h := &msg.LoopHello{ID: fmt.Sprintf("%08x", d.loopID), State: msg.LoopStop}
	if d.running {
		h.State = msg.LoopRun
	}
	return h
}

func (d *Device) startLoop() {
	d.release(-1)
	d.running = false
	d.FailSafe()
	for _, nd := range d.nodes {
		m := loopfmt.PinMode(nd)
		if m == "" {
			continue
		}
		s := msg.PinState{P: int(nd.P[0]), M: msg.Mode(m)}
		if nd.Op == loopfmt.OpDout {
			fs := int(nd.P[1])
			s.FS = &fs
		}
		d.pins[s.P] = s
	}
	d.vm, d.fired = loopfmt.New(d.nodes), nil
	d.running = true
}

func (d *Device) stopLoop() {
	d.release(-1)
	if d.running {
		d.running = false
		d.FailSafe()
	}
}

func cmdLoopStop(d *Device, _ json.RawMessage) (json.RawMessage, msg.Reason) {
	d.stopLoop()
	return nil, ""
}

func cmdLoopRun(d *Device, _ json.RawMessage) (json.RawMessage, msg.Reason) {
	d.startLoop()
	return nil, ""
}

func cmdLoopParam(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	a, ok := args[struct {
		I *int   `json:"i"`
		V *int32 `json:"v"`
	}](raw)
	if !ok || a.I == nil || a.V == nil {
		return nil, msg.ReasonInvalid
	}
	if d.vm == nil || d.vm.SetParam(*a.I, *a.V) != nil {
		return nil, msg.ReasonOutOfRange
	}
	return result(int(*a.V)), ""
}

func cmdLoopIn(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	a, ok := args[struct {
		I  *int   `json:"i"`
		V  *int32 `json:"v"`
		OK *int   `json:"ok"`
	}](raw)
	if !ok || a.I == nil || a.V == nil || a.OK == nil || (*a.OK != 0 && *a.OK != 1) {
		return nil, msg.ReasonInvalid
	}
	if d.vm == nil || d.vm.SetRemote(*a.I, *a.V, *a.OK == 1) != nil {
		return nil, msg.ReasonOutOfRange
	}
	return nil, ""
}

func cmdLoopForce(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	a, ok := args[struct {
		P *int `json:"p"`
		V *int `json:"v"`
	}](raw)
	if !ok || a.P == nil || !d.running {
		return nil, msg.ReasonInvalid
	}
	hi := -1
	for _, nd := range d.nodes {
		if int(nd.P[0]) != *a.P {
			continue
		}
		switch info, _ := loopfmt.Lookup(nd.Op); info.Pin {
		case loopfmt.PinDin:
			hi = max(hi, 1)
		case loopfmt.PinAin:
			hi = 4095
		}
	}
	if hi < 0 || a.V != nil && (*a.V < 0 || *a.V > hi) {
		return nil, msg.ReasonOutOfRange
	}
	if a.V == nil {
		d.release(*a.P)
		return nil, ""
	}
	if d.held == nil {
		d.held = map[int]int{}
	}
	if _, ok := d.held[*a.P]; !ok {
		d.held[*a.P] = d.pins[*a.P].V
	}
	d.setLevel(*a.P, *a.V)
	return result(*a.V), ""
}

func cmdLoopTune(d *Device, raw json.RawMessage) (json.RawMessage, msg.Reason) {
	a, ok := args[msg.LoopTune](raw)
	if !ok || d.nodes == nil || a.ID != fmt.Sprintf("%08x", d.loopID) || a.T == nil {
		return nil, msg.ReasonInvalid
	}
	if d.vm.Tune(a.T) != nil {
		return nil, msg.ReasonOutOfRange
	}
	for _, t := range a.T {
		d.nodes[t[0]].P = [2]int32{t[1], t[2]}
	}
	return nil, ""
}

func (d *Device) release(p int) {
	for q, v := range d.held {
		if p < 0 || q == p {
			delete(d.held, q)
			d.setLevel(q, v)
		}
	}
}

func (d *Device) applyLoop(l *msg.LoopDesired) {
	if l == nil || d.nodes == nil {
		return
	}
	switch {
	case l.Run && !d.running:
		d.startLoop()
	case !l.Run:
		d.stopLoop()
	}
	if l.Tune != nil {
		cmdLoopTune(d, mustJSON(l.Tune))
	}
	for i, v := range l.Params {
		cmdLoopParam(d, mustJSON(map[string]any{"i": i, "v": v}))
	}
}

func (d *Device) SetInput(p, v int) bool {
	if _, forced := d.held[p]; forced {
		d.held[p] = v
		return false
	}
	return d.setLevel(p, v)
}

func (d *Device) setLevel(p, v int) bool {
	st, ok := d.pins[p]
	if d.onBus(p) || ok && (st.M == msg.ModeOutput || st.M == msg.ModePWM) {
		return false
	}
	if !ok {
		st = msg.PinState{P: p, M: msg.ModeInput}
	} else if st.V == v {
		return false
	}
	old := st.V
	st.V = v
	d.pins[p] = st
	for i, nd := range d.nodes {
		if int(nd.P[0]) != p {
			continue
		}
		lvl := 1
		if nd.Op == loopfmt.OpTThresh {
			lvl = int(nd.P[1])
		} else if nd.Op != loopfmt.OpTEdge {
			continue
		}
		up, down := old < lvl && v >= lvl, old >= lvl && v < lvl
		if d.fired == nil {
			d.fired = map[int]uint8{}
		}
		if up {
			d.fired[i] |= loopfmt.FiredUp
		}
		if down {
			d.fired[i] |= loopfmt.FiredDown
		}
	}
	return true
}

func (d *Device) Scan(now uint32) (loopfmt.Result, bool) {
	if !d.running || d.vm == nil {
		return loopfmt.Result{}, false
	}
	in := loopfmt.Inputs{Now: now, Levels: map[int32]int32{}, Fired: d.fired}
	for p, s := range d.pins {
		in.Levels[int32(p)] = int32(s.V)
	}
	d.fired = nil
	r := d.vm.Scan(in)
	for _, w := range r.Writes {
		s := d.pins[int(w.Pin)]
		s.V = int(w.V)
		d.pins[int(w.Pin)] = s
	}
	return r, true
}

func (d *Device) LoopTelem() []loopfmt.Emit {
	if !d.running || d.vm == nil {
		return nil
	}
	return d.vm.Telem()
}

func (d *Device) Unlink() {
	d.release(-1)
	if d.vm != nil {
		d.vm.Unlink()
	}
}
