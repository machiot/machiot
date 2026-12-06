// Package loopfmt is the loop blob format (docs/loop.md): opcodes, encoding
// and validation. The opcode table must match spec/loop/opcodes.json;
// TestOpsMatchSpec fails when they drift.
package loopfmt

// Blob layout.
const (
	Magic      = 0x504C // "LP" little-endian
	Version    = 1
	HeaderSize = 8
	NodeSize   = 16
	MaxNodes   = 64
	Unused     = 0xFF // an input index that is not connected
)

// Op is a node opcode. 0 is never valid.
type Op uint8

// Opcodes, in the order of spec/loop/opcodes.json.
const (
	OpConst Op = iota + 1
	OpDin
	OpAin
	OpDout
	OpPwm
	OpAnd
	OpOr
	OpXor
	OpNot
	OpLt
	OpGt
	OpEq
	OpAdd
	OpSub
	OpMul
	OpDiv
	OpClamp
	OpMap
	OpTon
	OpTof
	OpTp
	OpCtu
	OpSr
	OpRise
	OpFall
	OpHyst
	OpTEdge
	OpTThresh
	OpTTick
	OpTBoot
	OpParam
	OpRemote
	OpRemoteOk
	OpEmitEvt
	OpEmitTelem
	OpI2cRd   // 36: the last good reading of an I2C target, read every p1 ms
	OpI2cOk   // 37: 1 when the I2C_RD in in0 read successfully last time
	OpI2cWr   // 38: writes in0 (clamped to the format) to an I2C target on change
	OpI2cDisp // 39: formats and displays in0 on an I2C LCD (HD44780) or OLED (SSD1306)
)

// Node is one node record (see docs/loop.md, Node table). Node i writes slot i.
type Node struct {
	Op    Op
	Flags uint8
	In    [3]uint8 // input slot indices; Unused when not connected
	P     [2]int32
}

// Flag bits (docs/loop.md). Their meaning depends on the opcode.
const (
	FlagPullMask uint8 = 0x03 // DIN, T_EDGE: 0 none, 1 up, 2 down
	FlagPullUp   uint8 = 0x01
	FlagPullDown uint8 = 0x02
	FlagUp       uint8 = 0x04 // T_EDGE rising edge, T_THRESH upward crossing
	FlagDown     uint8 = 0x08 // T_EDGE falling edge, T_THRESH downward crossing
	FlagFallback  uint8 = 0x01 // REMOTE: output p0 when not fresh; clear = hold
	FlagRaw       uint8 = 0x01 // I2C_RD, I2C_WR: no register byte (PCF8574-style chips)
	FlagBacklight uint8 = 0x01 // I2C_DISP: HD44780 LCD backlight on
)

// Pin is how a node uses the pin in its p0.
type Pin string

const (
	PinNone Pin = ""
	PinDin  Pin = "din"  // digital read; pull from the flags
	PinAin  Pin = "ain"  // ADC read
	PinDout Pin = "dout" // digital write
	PinPwm  Pin = "pwm"  // PWM write
)

// Limit names the per-program limit a node counts towards.
type Limit string

const (
	LimitNone     Limit = ""
	LimitParams   Limit = "params"
	LimitRemotes  Limit = "remotes"
	LimitEmits    Limit = "emits"
	LimitTriggers Limit = "triggers" // T_EDGE + T_THRESH, one sampler watcher each
	LimitI2C      Limit = "i2c"      // I2C_RD + I2C_WR, one LoopI2c slot each
)

// Limits are the per-program node limits (see docs/loop.md, Node table).
var Limits = map[Limit]int{LimitParams: 8, LimitRemotes: 8, LimitEmits: 4, LimitTriggers: 16, LimitI2C: 8}

// OpInfo describes one opcode's record shape.
type OpInfo struct {
	Name   string `json:"name"`
	Code   Op     `json:"code"`
	In     int    `json:"in"`     // required inputs, from in0
	Opt    int    `json:"opt"`    // optional inputs after the required ones
	Params int    `json:"params"` // used parameters, from p0; the rest must be 0
	Flags  uint8  `json:"flags"`  // allowed flag bits
	Pin    Pin    `json:"pin"`
	Limit  Limit  `json:"limit"`
}

// Ops lists every opcode in code order: Ops[i].Code == Op(i+1).
var Ops = []OpInfo{
	{"CONST", OpConst, 0, 0, 1, 0, PinNone, LimitNone},
	{"DIN", OpDin, 0, 0, 1, FlagPullMask, PinDin, LimitNone},
	{"AIN", OpAin, 0, 0, 1, 0, PinAin, LimitNone},
	{"DOUT", OpDout, 1, 0, 2, 0, PinDout, LimitNone},
	{"PWM", OpPwm, 1, 0, 2, 0, PinPwm, LimitNone},
	{"AND", OpAnd, 2, 1, 0, 0, PinNone, LimitNone},
	{"OR", OpOr, 2, 1, 0, 0, PinNone, LimitNone},
	{"XOR", OpXor, 2, 1, 0, 0, PinNone, LimitNone},
	{"NOT", OpNot, 1, 0, 0, 0, PinNone, LimitNone},
	{"LT", OpLt, 2, 0, 0, 0, PinNone, LimitNone},
	{"GT", OpGt, 2, 0, 0, 0, PinNone, LimitNone},
	{"EQ", OpEq, 2, 0, 0, 0, PinNone, LimitNone},
	{"ADD", OpAdd, 2, 0, 0, 0, PinNone, LimitNone},
	{"SUB", OpSub, 2, 0, 0, 0, PinNone, LimitNone},
	{"MUL", OpMul, 2, 0, 0, 0, PinNone, LimitNone},
	{"DIV", OpDiv, 2, 0, 0, 0, PinNone, LimitNone},
	{"CLAMP", OpClamp, 1, 0, 2, 0, PinNone, LimitNone},
	{"MAP", OpMap, 1, 0, 2, 0, PinNone, LimitNone},
	{"TON", OpTon, 1, 0, 1, 0, PinNone, LimitNone},
	{"TOF", OpTof, 1, 0, 1, 0, PinNone, LimitNone},
	{"TP", OpTp, 1, 0, 1, 0, PinNone, LimitNone},
	{"CTU", OpCtu, 1, 1, 1, 0, PinNone, LimitNone},
	{"SR", OpSr, 2, 0, 0, 0, PinNone, LimitNone},
	{"RISE", OpRise, 1, 0, 0, 0, PinNone, LimitNone},
	{"FALL", OpFall, 1, 0, 0, 0, PinNone, LimitNone},
	{"HYST", OpHyst, 1, 0, 2, 0, PinNone, LimitNone},
	{"T_EDGE", OpTEdge, 0, 0, 1, FlagPullMask | FlagUp | FlagDown, PinDin, LimitTriggers},
	{"T_THRESH", OpTThresh, 0, 0, 2, FlagUp | FlagDown, PinAin, LimitTriggers},
	{"T_TICK", OpTTick, 0, 0, 1, 0, PinNone, LimitNone},
	{"T_BOOT", OpTBoot, 0, 0, 0, 0, PinNone, LimitNone},
	{"PARAM", OpParam, 0, 0, 2, 0, PinNone, LimitParams},
	{"REMOTE", OpRemote, 0, 0, 1, FlagFallback, PinNone, LimitRemotes},
	{"REMOTE_OK", OpRemoteOk, 1, 0, 0, 0, PinNone, LimitNone},
	{"EMIT_EVT", OpEmitEvt, 1, 0, 0, 0, PinNone, LimitEmits},
	{"EMIT_TELEM", OpEmitTelem, 1, 0, 0, 0, PinNone, LimitEmits},
	{"I2C_RD", OpI2cRd, 0, 0, 2, FlagRaw, PinNone, LimitI2C},
	{"I2C_OK", OpI2cOk, 1, 0, 0, 0, PinNone, LimitNone},
	{"I2C_WR", OpI2cWr, 1, 0, 1, FlagRaw, PinNone, LimitI2C},
	{"I2C_DISP", OpI2cDisp, 1, 0, 1, FlagBacklight, PinNone, LimitI2C},
}

// Lookup returns the description of op, or false for an unknown opcode.
func Lookup(op Op) (OpInfo, bool) {
	if op == 0 || int(op) > len(Ops) {
		return OpInfo{}, false
	}
	return Ops[op-1], true
}

// OpByName returns the opcode with the opcodes.json name, such as "T_EDGE".
func OpByName(name string) (Op, bool) {
	for _, o := range Ops {
		if o.Name == name {
			return o.Code, true
		}
	}
	return 0, false
}

// Pack16 packs two int16 into one parameter, lo in the low half (MAP ranges,
// PARAM min and max).
func Pack16(lo, hi int16) int32 {
	return int32(uint32(uint16(lo)) | uint32(uint16(hi))<<16)
}

// Unpack16 is the inverse of Pack16.
func Unpack16(p int32) (lo, hi int16) {
	u := uint32(p)
	return int16(uint16(u)), int16(uint16(u >> 16))
}

// I2C value formats, the fmt field of an I2C target (docs/loop.md, Opcodes).
const (
	I2CU8 uint8 = iota
	I2CS8
	I2CU16BE
	I2CS16BE
	I2CU16LE
	I2CS16LE
)

// I2CFormats are the format names by fmt, as the graph's "format" param spells them.
var I2CFormats = []string{"u8", "s8", "u16be", "s16be", "u16le", "s16le"}

// PackI2C is an I2C target p0: addr | reg<<8 | fmt<<16.
func PackI2C(addr, reg, f uint8) int32 { return int32(addr) | int32(reg)<<8 | int32(f)<<16 }

// UnpackI2C splits a target p0. It ignores the reserved bits; Validate rejects them.
func UnpackI2C(p int32) (addr, reg, f uint8) { return uint8(p), uint8(p >> 8), uint8(p>>16) & 0x0F }

// I2CMax is the largest value I2C_WR writes in format f (u8, u16be or u16le).
func I2CMax(f uint8) int32 {
	if f == I2CU8 {
		return 255
	}
	return 65535
}

// I2C display drivers, the driver field of an I2C_DISP target (docs/loop.md, Opcodes).
const (
	I2CDispHD44780 uint8 = 0
	I2CDispSSD1306 uint8 = 1
)

// I2CDispDrivers are the driver names by code, as the graph's "driver" param spells them.
var I2CDispDrivers = []string{"hd44780", "ssd1306"}

// PackI2CDisp is an I2C_DISP target p0: addr | driver<<8 | line<<12.
func PackI2CDisp(addr, driver, line uint8) int32 {
	return int32(addr) | int32(driver)<<8 | int32(line)<<12
}

// UnpackI2CDisp splits an I2C_DISP target p0. It ignores reserved bits; Validate rejects them.
func UnpackI2CDisp(p int32) (addr, driver, line uint8) {
	return uint8(p), uint8(p>>8) & 0x0F, uint8(p>>12) & 0x0F
}

// UsesI2C reports whether the program has an I2C node.
func UsesI2C(nodes []Node) bool {
	for _, nd := range nodes {
		if nd.Op == OpI2cRd || nd.Op == OpI2cWr || nd.Op == OpI2cDisp {
			return true
		}
	}
	return false
}
