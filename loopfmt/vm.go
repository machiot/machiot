package loopfmt

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Fired bits in Inputs.Fired, as the firmware sampler reports them
// (kFiredUp, kFiredDown). A trigger node's edge flags shifted right by 2
// select them.
const (
	FiredUp   uint8 = 0x01
	FiredDown uint8 = 0x02
)

// I2CRead is one I2C_RD node's latched read: the last good value, and whether the last read succeeded.
type I2CRead struct {
	V  int32
	OK bool
}

// Inputs is what one scan reads.
type Inputs struct {
	Now    uint32          // monotonic ms; may roll over
	Levels map[int32]int32 // pin → debounced level (DIN) or raw ADC (AIN); missing reads 0
	Fired  map[int]uint8   // trigger node index → FiredUp|FiredDown since the last scan
	I2C    map[int]I2CRead // I2C_RD node index → its read; missing reads {0, false}
}

// Write is an output change: node, pin and the new level or duty.
type Write struct {
	Node   int
	Pin, V int32
}

// Emit is an EMIT_EVT change, or an EMIT_TELEM reading from Telem.
type Emit struct {
	Node int
	V    int32
}

// Result is what one scan did, in node order.
type Result struct {
	Writes []Write
	Events []Emit
	I2C    []Emit // I2C_WR changes: node and the value to write
}

// state is per-node memory, zero when a loop starts.
type state struct {
	q       int32  // latched output, last written or emitted value, count
	t       uint32 // timer start
	on      bool   // timer running
	prev    bool   // last input, for edges
	written bool   // q has been written or emitted at least once
}

// remote is one REMOTE input (loop.in). It starts not fresh, with p0 as its value.
type remote struct {
	v  int32
	ok bool // fresh
}

// VM runs one loop program.
type VM struct {
	nodes   []Node
	slots   []int32
	st      []state
	idx     []int    // PARAM or REMOTE node → its index among nodes of its kind
	params  []int32  // current PARAM values, by index
	pnode   []int    // PARAM index → node
	remotes []remote // REMOTE index → input
	booted  bool     // a scan has run
}

// New starts a loop. nodes must have passed Validate.
func New(nodes []Node) *VM {
	nodes = slices.Clone(nodes) // Tune writes its own copy
	m := &VM{nodes: nodes, slots: make([]int32, len(nodes)), st: make([]state, len(nodes)), idx: make([]int, len(nodes))}
	for i, nd := range nodes {
		switch nd.Op {
		case OpParam:
			m.idx[i] = len(m.params)
			m.params = append(m.params, nd.P[0])
			m.pnode = append(m.pnode, i)
		case OpRemote:
			m.idx[i] = len(m.remotes)
			m.remotes = append(m.remotes, remote{v: nd.P[0]})
		}
	}
	return m
}

// ErrRange reports a PARAM or REMOTE index, or a PARAM value, out of range
// (the out_of_range rejection of loop.param and loop.in).
var ErrRange = errors.New("loopfmt: out of range")

// SetParam sets PARAM i (loop.param). v must be within that PARAM's min and max.
func (m *VM) SetParam(i int, v int32) error {
	if i < 0 || i >= len(m.params) {
		return fmt.Errorf("%w: no PARAM %d", ErrRange, i)
	}
	lo, hi := Unpack16(m.nodes[m.pnode[i]].P[1])
	if v < int32(lo) || v > int32(hi) {
		return fmt.Errorf("%w: %d is outside %d..%d", ErrRange, v, lo, hi)
	}
	m.params[i] = v
	return nil
}

// Tune applies loop.tune: every entry is checked (CheckTune) before any is applied. The loop keeps
// its state; a PARAM whose value falls outside its new range takes its new default.
func (m *VM) Tune(ts []Tune) error {
	for _, t := range ts {
		if err := CheckTune(m.nodes, t); err != nil {
			return err
		}
	}
	for _, t := range ts {
		n := int(t[0])
		m.nodes[n].P = [2]int32{t[1], t[2]}
		if m.nodes[n].Op == OpParam {
			lo, hi := Unpack16(t[2])
			if v := m.params[m.idx[n]]; v < int32(lo) || v > int32(hi) {
				m.params[m.idx[n]] = t[1]
			}
		}
	}
	return nil
}

// Slot is node i's output after the last scan.
func (m *VM) Slot(i int) int32 { return m.slots[i] }

// SetRemote applies loop.in to REMOTE i. v is kept only when ok; ok false
// marks the input not fresh and keeps the last value.
func (m *VM) SetRemote(i int, v int32, ok bool) error {
	if i < 0 || i >= len(m.remotes) {
		return fmt.Errorf("%w: no REMOTE %d", ErrRange, i)
	}
	if ok {
		m.remotes[i].v = v
	}
	m.remotes[i].ok = ok
	return nil
}

// Unlink marks every REMOTE not fresh. The device calls it when its link drops.
func (m *VM) Unlink() {
	for i := range m.remotes {
		m.remotes[i].ok = false
	}
}

// Telem is each EMIT_TELEM node and its value after the last scan.
func (m *VM) Telem() []Emit {
	var out []Emit
	for i, nd := range m.nodes {
		if nd.Op == OpEmitTelem {
			out = append(out, Emit{Node: i, V: m.slots[i]})
		}
	}
	return out
}

// Scan evaluates every node once, in order.
func (m *VM) Scan(in Inputs) Result {
	var r Result
	for i, nd := range m.nodes {
		m.slots[i] = m.eval(i, nd, in, &r)
	}
	m.booted = true
	return r
}

// arg is input k's value; an unused input reads 0.
func (m *VM) arg(nd Node, k int) int32 {
	if nd.In[k] == Unused {
		return 0
	}
	return m.slots[nd.In[k]]
}

func bit(x int32) int32 {
	if x != 0 {
		return 1
	}
	return 0
}

func boolv(c bool) int32 {
	if c {
		return 1
	}
	return 0
}

func sat(x int64) int32 { return int32(min(max(x, math.MinInt32), math.MaxInt32)) }

func (m *VM) eval(i int, nd Node, in Inputs, r *Result) int32 {
	a, b := m.arg(nd, 0), m.arg(nd, 1)
	s := &m.st[i]
	switch nd.Op {
	case OpConst:
		return nd.P[0]
	case OpDin, OpAin:
		return in.Levels[nd.P[0]]
	case OpDout:
		return m.write(i, nd, bit(a), r)
	case OpPwm:
		return m.write(i, nd, min(max(a, 0), 1000), r)
	case OpAnd:
		v := bit(a) & bit(b)
		if nd.In[2] != Unused {
			v &= bit(m.arg(nd, 2))
		}
		return v
	case OpOr:
		v := bit(a) | bit(b)
		if nd.In[2] != Unused {
			v |= bit(m.arg(nd, 2))
		}
		return v
	case OpXor:
		v := bit(a) ^ bit(b)
		if nd.In[2] != Unused {
			v ^= bit(m.arg(nd, 2))
		}
		return v
	case OpNot:
		return 1 - bit(a)
	case OpLt:
		return boolv(a < b)
	case OpGt:
		return boolv(a > b)
	case OpEq:
		return boolv(a == b)
	case OpAdd:
		return sat(int64(a) + int64(b))
	case OpSub:
		return sat(int64(a) - int64(b))
	case OpMul:
		return sat(int64(a) * int64(b))
	case OpDiv:
		if b == 0 {
			return 0
		}
		return sat(int64(a) / int64(b))
	case OpClamp:
		return min(max(a, nd.P[0]), nd.P[1])
	case OpMap:
		return mapRange(a, nd.P[0], nd.P[1])
	case OpTon:
		if a == 0 {
			s.on = false
			return 0
		}
		if !s.on {
			s.on, s.t = true, in.Now
		}
		return boolv(in.Now-s.t >= uint32(nd.P[0]))
	case OpTof:
		if a != 0 {
			s.q, s.on = 1, false
			return 1
		}
		if s.q == 1 && !s.on {
			s.on, s.t = true, in.Now
		}
		if s.on && in.Now-s.t >= uint32(nd.P[0]) {
			s.q, s.on = 0, false
		}
		return s.q
	case OpTp:
		if s.on && in.Now-s.t >= uint32(nd.P[0]) {
			s.on = false
		}
		if up, _ := edges(s, a); up && !s.on {
			s.on, s.t = true, in.Now
		}
		return boolv(s.on)
	case OpCtu:
		if up, _ := edges(s, a); up && s.q < nd.P[0] {
			s.q++
		}
		if b != 0 {
			s.q = 0
		}
		return s.q
	case OpSr:
		if a != 0 {
			s.q = 1
		}
		if b != 0 {
			s.q = 0
		}
		return s.q
	case OpRise:
		up, _ := edges(s, a)
		return boolv(up)
	case OpFall:
		_, down := edges(s, a)
		return boolv(down)
	case OpHyst:
		if a > nd.P[1] {
			s.q = 1
		} else if a < nd.P[0] {
			s.q = 0
		}
		return s.q
	case OpTEdge, OpTThresh:
		return boolv(in.Fired[i]&(nd.Flags>>2) != 0)
	case OpTTick:
		if !m.booted {
			s.t = in.Now
			return 0
		}
		if in.Now-s.t < uint32(nd.P[0]) {
			return 0
		}
		s.t = in.Now
		return 1
	case OpTBoot:
		return boolv(!m.booted)
	case OpParam:
		return m.params[m.idx[i]]
	case OpRemote:
		rm := m.remotes[m.idx[i]]
		if !rm.ok && nd.Flags&FlagFallback != 0 {
			return nd.P[0]
		}
		return rm.v
	case OpRemoteOk:
		return boolv(m.remotes[m.idx[nd.In[0]]].ok)
	case OpI2cRd:
		return in.I2C[i].V
	case OpI2cOk:
		return boolv(in.I2C[int(nd.In[0])].OK)
	case OpI2cWr:
		_, _, f := UnpackI2C(nd.P[0])
		v := min(max(a, 0), I2CMax(f))
		if !s.written || s.q != v {
			r.I2C = append(r.I2C, Emit{Node: i, V: v})
			s.q, s.written = v, true
		}
		return v
	case OpI2cDisp:
		return a
	case OpEmitEvt:
		if !s.written || s.q != a {
			r.Events = append(r.Events, Emit{Node: i, V: a})
			s.q, s.written = a, true
		}
		return a
	case OpEmitTelem:
		return a
	}
	panic(fmt.Sprintf("loopfmt: VM has no case for opcode %d; was the program validated?", nd.Op))
}

// write records an output change. The first scan always writes.
func (m *VM) write(i int, nd Node, v int32, r *Result) int32 {
	s := &m.st[i]
	if !s.written || s.q != v {
		r.Writes = append(r.Writes, Write{Node: i, Pin: nd.P[0], V: v})
		s.q, s.written = v, true
	}
	return v
}

// mapRange is MAP: (x−a)·(d−c)/(b−a)+c over the packed ranges in and out,
// truncating, with b = a giving c. It does not clamp.
func mapRange(x, in, out int32) int32 {
	a, b := Unpack16(in)
	c, d := Unpack16(out)
	if a == b {
		return int32(c)
	}
	return sat((int64(x)-int64(a))*(int64(d)-int64(c))/(int64(b)-int64(a)) + int64(c))
}

// edges reports whether x rose or fell since the last scan. The previous
// input starts at 0.
func edges(s *state, x int32) (up, down bool) {
	now := x != 0
	up, down = now && !s.prev, !now && s.prev
	s.prev = now
	return up, down
}
