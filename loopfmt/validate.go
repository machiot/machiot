package loopfmt

import (
	"fmt"
	"strings"

	"github.com/machiot/machiot/profiles"
)

// NodeError is one Validate failure. Node is -1 for a whole-program error.
// Reason is the ack reason the device rejects the loop with (protocol §4).
type NodeError struct {
	Node   int    `json:"node"`
	Reason string `json:"reason"`
	Msg    string `json:"msg"`
}

func (e NodeError) Error() string {
	if e.Node < 0 {
		return e.Msg
	}
	return fmt.Sprintf("node %d: %s", e.Node, e.Msg)
}

// Errors is every failure Validate found.
type Errors []NodeError

func (es Errors) Error() string {
	s := make([]string, len(es))
	for i, e := range es {
		s[i] = e.Error()
	}
	return strings.Join(s, "; ")
}

// limitNames are the node kinds each limit counts, for messages, in check order.
var limitNames = []struct {
	l    Limit
	name string
}{
	{LimitParams, "PARAM"},
	{LimitRemotes, "REMOTE"},
	{LimitEmits, "EMIT_EVT and EMIT_TELEM"},
	{LimitTriggers, "T_EDGE and T_THRESH"},
	{LimitI2C, "I2C_RD, I2C_WR and I2C_DISP"},
}

type validator struct {
	nodes []Node
	prof  profiles.Profile
	pins  map[int]pinUse // first node to use each pin
	i2c   bool           // the program has I2C_RD or I2C_WR nodes
	errs  Errors
}

type pinUse struct {
	mode string
	node int
}

// fail records an invalid error.
func (v *validator) fail(node int, format string, a ...any) {
	v.failR(node, "invalid", format, a...)
}

// failR records an error with its rejection reason.
func (v *validator) failR(node int, reason, format string, a ...any) {
	v.errs = append(v.errs, NodeError{Node: node, Reason: reason, Msg: fmt.Sprintf(format, a...)})
}

// Validate checks a decoded program for board p. It returns nil
// or Errors listing every failure: node errors in node order, then program errors.
func Validate(nodes []Node, p profiles.Profile) error {
	v := &validator{nodes: nodes, prof: p, pins: map[int]pinUse{}, i2c: UsesI2C(nodes)}
	counts := map[Limit]int{}
	for i, nd := range nodes {
		info, ok := Lookup(nd.Op)
		if !ok {
			v.failR(i, "unsupported", "unknown opcode %d", nd.Op)
			continue
		}
		v.inputs(i, nd, info)
		v.flags(i, nd, info)
		v.params(i, nd, info)
		v.pin(i, nd, info)
		counts[info.Limit]++
	}
	if len(nodes) == 0 || len(nodes) > MaxNodes {
		v.fail(-1, "a loop has 1 to %d nodes, not %d", MaxNodes, len(nodes))
	}
	for _, ln := range limitNames {
		if counts[ln.l] > Limits[ln.l] {
			v.fail(-1, "too many %s nodes: %d, at most %d", ln.name, counts[ln.l], Limits[ln.l])
		}
	}
	if len(v.errs) == 0 {
		return nil
	}
	return v.errs
}

func (v *validator) inputs(i int, nd Node, info OpInfo) {
	for k, in := range nd.In {
		switch {
		case k < info.In && in == Unused:
			v.fail(i, "input %d is not connected", k)
		case k >= info.In+info.Opt && in != Unused:
			v.fail(i, "input %d must be unused (0xFF)", k)
		case in != Unused && int(in) >= i:
			v.fail(i, "input %d must come from an earlier node, not node %d", k, in)
		}
	}
	if nd.Op == OpRemoteOk && nd.In[0] != Unused && int(nd.In[0]) < i && v.nodes[nd.In[0]].Op != OpRemote {
		v.fail(i, "input 0 must be a REMOTE node")
	}
	if nd.Op == OpI2cOk && nd.In[0] != Unused && int(nd.In[0]) < i && v.nodes[nd.In[0]].Op != OpI2cRd {
		v.fail(i, "input 0 must be an I2C_RD node")
	}
}

func (v *validator) flags(i int, nd Node, info OpInfo) {
	if nd.Flags&^info.Flags != 0 {
		v.fail(i, "flags 0x%02x not allowed", nd.Flags)
		return
	}
	if info.Pin == PinDin && nd.Flags&FlagPullMask == FlagPullMask {
		v.fail(i, "pull must be none, up or down")
	}
	if info.Limit == LimitTriggers && nd.Flags&(FlagUp|FlagDown) == 0 {
		v.fail(i, "choose up, down or both")
	}
}

func (v *validator) params(i int, nd Node, info OpInfo) {
	for k := info.Params; k < len(nd.P); k++ {
		if nd.P[k] != 0 {
			v.fail(i, "p%d must be 0", k)
		}
	}
	switch nd.Op {
	case OpI2cRd, OpI2cWr:
		v.target(i, nd)
		if nd.Op == OpI2cRd && (nd.P[1] < 10 || nd.P[1] > 60000) {
			v.failR(i, "out_of_range", "read period %d ms is outside 10..60000", nd.P[1])
		}
	case OpI2cDisp:
		v.dispTarget(i, nd)
		v.dispBacklight(i, nd)
	case OpDout:
		if nd.P[1] != 0 && nd.P[1] != 1 {
			v.fail(i, "fail-safe level must be 0 or 1")
		}
	case OpClamp, OpHyst:
		if nd.P[0] > nd.P[1] {
			v.fail(i, "lo %d is above hi %d", nd.P[0], nd.P[1])
		}
	case OpTon, OpTof, OpTp, OpTTick:
		if nd.P[0] <= 0 {
			v.fail(i, "time must be at least 1 ms")
		}
	case OpCtu:
		if nd.P[0] <= 0 {
			v.fail(i, "upper limit must be at least 1")
		}
	case OpParam:
		lo, hi := Unpack16(nd.P[1])
		switch {
		case lo > hi:
			v.fail(i, "min %d is above max %d", lo, hi)
		case nd.P[0] < int32(lo) || nd.P[0] > int32(hi):
			v.fail(i, "default %d is outside %d..%d", nd.P[0], lo, hi)
		}
	}
}

// target checks an I2C node's p0 (addr | reg<<8 | fmt<<16) and that the board has a bus.
func (v *validator) target(i int, nd Node) {
	if !v.prof.HasCap("i2c") || v.prof.I2C == nil {
		v.failR(i, "unsupported", "board %s has no I2C bus", v.prof.ID)
		return
	}
	if nd.P[0]&^0x000FFF7F != 0 {
		v.fail(i, "target bits 7 and 20-31 must be 0")
		return
	}
	addr, reg, f := UnpackI2C(nd.P[0])
	switch {
	case addr < 0x08 || addr > 0x77:
		v.failR(i, "out_of_range", "address 0x%02x is outside 0x08..0x77", addr)
	case f > I2CS16LE:
		v.fail(i, "format %d is not 0..5", f)
	case nd.Op == OpI2cWr && f != I2CU8 && f != I2CU16BE && f != I2CU16LE:
		v.fail(i, "I2C_WR writes u8, u16be or u16le")
	case nd.Flags&FlagRaw != 0 && reg != 0:
		v.fail(i, "raw mode has no register; set reg to 0")
	}
}

// dispTarget checks an I2C_DISP node's p0 (addr | driver<<8 | line<<12) and that the board has a bus.
func (v *validator) dispTarget(i int, nd Node) {
	if !v.prof.HasCap("i2c") || v.prof.I2C == nil {
		v.failR(i, "unsupported", "board %s has no I2C bus", v.prof.ID)
		return
	}
	if nd.P[0]&^0x0000FF7F != 0 {
		v.fail(i, "target bits 7 and 16-31 must be 0")
		return
	}
	addr, drv, line := UnpackI2CDisp(nd.P[0])
	switch {
	case addr < 0x08 || addr > 0x77:
		v.failR(i, "out_of_range", "address 0x%02x is outside 0x08..0x77", addr)
	case drv > I2CDispSSD1306:
		v.fail(i, "driver %d is not 0..1", drv)
	case drv == I2CDispHD44780 && line > 3:
		v.failR(i, "out_of_range", "HD44780 line %d is outside 0..3", line)
	case drv == I2CDispSSD1306 && line > 7:
		v.failR(i, "out_of_range", "SSD1306 line %d is outside 0..7", line)
	}
}

// dispBacklight checks that an HD44780 node's backlight matches the earlier nodes on the same LCD:
// the backlight is one setting for the whole display.
func (v *validator) dispBacklight(i int, nd Node) {
	addr, drv, _ := UnpackI2CDisp(nd.P[0])
	if drv != I2CDispHD44780 {
		return
	}
	for j, prev := range v.nodes[:i] {
		pa, pd, _ := UnpackI2CDisp(prev.P[0])
		if prev.Op == OpI2cDisp && pd == drv && pa == addr {
			if (prev.Flags^nd.Flags)&FlagBacklight != 0 {
				v.fail(i, "backlight must match node %d on the same LCD at 0x%02x", j, addr)
			}
			return
		}
	}
}

// PinMode is the pin.mode the node needs on the pin in its p0, or "" when the
// node uses no pin.
func PinMode(nd Node) string {
	info, _ := Lookup(nd.Op)
	switch info.Pin {
	case PinDin:
		switch nd.Flags & FlagPullMask {
		case FlagPullUp:
			return "input_pullup"
		case FlagPullDown:
			return "input_pulldown"
		}
		return "input"
	case PinAin:
		return "adc"
	case PinDout:
		return "output"
	case PinPwm:
		return "pwm"
	}
	return ""
}

func (v *validator) pin(i int, nd Node, info OpInfo) {
	if info.Pin == PinNone {
		return
	}
	if nd.Op == OpPwm && nd.P[1] != 0 &&
		(nd.P[1] < int32(v.prof.PWM.FreqMin) || nd.P[1] > int32(v.prof.PWM.FreqMax)) {
		v.failR(i, "out_of_range", "frequency %d Hz is outside %d..%d", nd.P[1], v.prof.PWM.FreqMin, v.prof.PWM.FreqMax)
	}
	mode := PinMode(nd)
	pin, ok := v.prof.Pin(int(nd.P[0]))
	switch {
	case !ok:
		v.fail(i, "pin %d does not exist on %s", nd.P[0], v.prof.ID)
		return
	case pin.Reserved != "":
		v.failR(i, "reserved_pin", "pin %d is reserved: %s", pin.P, pin.Reserved)
		return
	case v.i2c && v.busPin(pin.P):
		v.failR(i, "reserved_pin", "pin %d is the I2C bus's; a loop with I2C nodes cannot use it", pin.P)
		return
	case !pin.Allows(mode):
		reason := "unsupported"
		if pin.InputOnly && (mode == "output" || mode == "pwm") {
			reason = "input_only"
		}
		v.failR(i, reason, "pin %d cannot be %s", pin.P, mode)
		return
	}
	u, seen := v.pins[pin.P]
	switch {
	case !seen:
		v.pins[pin.P] = pinUse{mode: mode, node: i}
	case u.mode != mode:
		v.fail(i, "pin %d is already %s (node %d)", pin.P, u.mode, u.node)
	case info.Pin == PinDout || info.Pin == PinPwm:
		v.fail(i, "pin %d is already driven by node %d", pin.P, u.node)
	}
}

// busPin reports whether p is in any of the board's SDA/SCL pairs: the device may start the bus on the first.
func (v *validator) busPin(p int) bool {
	if v.prof.I2C == nil {
		return false
	}
	for _, bp := range v.prof.I2C.Pins {
		if p == bp.SDA || p == bp.SCL {
			return true
		}
	}
	return false
}
