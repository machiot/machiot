package loopfmt

import "fmt"

// Tunable is which params of op a running loop takes from loop.tune (docs/loop.md, Tuning): bit 0 p0, bit 1 p1.
// The rest (pins, pulls, fail-safe levels, PWM frequency, triggers, I2C targets and display setup) set up hardware when the
// loop starts, so changing them needs a build.
func Tunable(op Op) uint8 {
	switch op {
	case OpConst, OpTon, OpTof, OpTp, OpCtu, OpTTick, OpRemote:
		return 1
	case OpClamp, OpMap, OpHyst, OpParam:
		return 3
	case OpI2cRd:
		return 2 // the read period; the target needs a build
	}
	return 0
}

// Tune is one loop.tune entry: node n's p0 and p1.
type Tune [3]int32

// Tunes lists every tunable node's params in node order: what loop.tune sends.
func Tunes(nodes []Node) []Tune {
	out := []Tune{}
	for i, nd := range nodes {
		if Tunable(nd.Op) != 0 {
			out = append(out, Tune{int32(i), nd.P[0], nd.P[1]})
		}
	}
	return out
}

// Blank is nodes with every tunable param 0: the shape the loop id covers, so a tune keeps it.
func Blank(nodes []Node) []Node {
	out := make([]Node, len(nodes))
	for i, nd := range nodes {
		m := Tunable(nd.Op)
		for k := range nd.P {
			if m&(1<<k) != 0 {
				nd.P[k] = 0
			}
		}
		out[i] = nd
	}
	return out
}

// CheckTune is whether t may change nodes: a tunable node, its other params unchanged, and the
// params Validate would accept. The firmware's loop::checkTune makes the same checks.
func CheckTune(nodes []Node, t Tune) error {
	n := int(t[0])
	if n < 0 || n >= len(nodes) {
		return fmt.Errorf("%w: no node %d", ErrRange, n)
	}
	nd := nodes[n]
	info, _ := Lookup(nd.Op)
	m := Tunable(nd.Op)
	if m == 0 {
		return fmt.Errorf("%w: node %d (%s) has no tunable params", ErrRange, n, info.Name)
	}
	for k := range nd.P {
		if m&(1<<k) == 0 && t[1+k] != nd.P[k] {
			return fmt.Errorf("%w: node %d p%d needs a build", ErrRange, n, k)
		}
	}
	nd.P = [2]int32{t[1], t[2]}
	v := validator{}
	v.params(n, nd, info)
	if len(v.errs) > 0 {
		return fmt.Errorf("%w: %v", ErrRange, v.errs[0].Msg)
	}
	return nil
}
