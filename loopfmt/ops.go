package loopfmt

const (
	Magic      = 0x504C
	Version    = 1
	HeaderSize = 8
	NodeSize   = 16
	MaxNodes   = 64
	Unused     = 0xFF
)

type Op uint8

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
	OpI2cRd
	OpI2cOk
	OpI2cWr
	OpI2cDisp
)

type Node struct {
	Op    Op
	Flags uint8
	In    [3]uint8
	P     [2]int32
}

const (
	FlagPullMask  uint8 = 0x03
	FlagPullUp    uint8 = 0x01
	FlagPullDown  uint8 = 0x02
	FlagUp        uint8 = 0x04
	FlagDown      uint8 = 0x08
	FlagFallback  uint8 = 0x01
	FlagRaw       uint8 = 0x01
	FlagBacklight uint8 = 0x01
)

type Pin string

const (
	PinNone Pin = ""
	PinDin  Pin = "din"
	PinAin  Pin = "ain"
	PinDout Pin = "dout"
	PinPwm  Pin = "pwm"
)

type Limit string

const (
	LimitNone     Limit = ""
	LimitParams   Limit = "params"
	LimitRemotes  Limit = "remotes"
	LimitEmits    Limit = "emits"
	LimitTriggers Limit = "triggers"
	LimitI2C      Limit = "i2c"
)

var Limits = map[Limit]int{LimitParams: 8, LimitRemotes: 8, LimitEmits: 4, LimitTriggers: 16, LimitI2C: 8}

type OpInfo struct {
	Name   string `json:"name"`
	Code   Op     `json:"code"`
	In     int    `json:"in"`
	Opt    int    `json:"opt"`
	Params int    `json:"params"`
	Flags  uint8  `json:"flags"`
	Pin    Pin    `json:"pin"`
	Limit  Limit  `json:"limit"`
}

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

func Lookup(op Op) (OpInfo, bool) {
	if op == 0 || int(op) > len(Ops) {
		return OpInfo{}, false
	}
	return Ops[op-1], true
}

func OpByName(name string) (Op, bool) {
	for _, o := range Ops {
		if o.Name == name {
			return o.Code, true
		}
	}
	return 0, false
}

func Pack16(lo, hi int16) int32 {
	return int32(uint32(uint16(lo)) | uint32(uint16(hi))<<16)
}

func Unpack16(p int32) (lo, hi int16) {
	u := uint32(p)
	return int16(uint16(u)), int16(uint16(u >> 16))
}

const (
	I2CU8 uint8 = iota
	I2CS8
	I2CU16BE
	I2CS16BE
	I2CU16LE
	I2CS16LE
)

var I2CFormats = []string{"u8", "s8", "u16be", "s16be", "u16le", "s16le"}

func PackI2C(addr, reg, f uint8) int32 { return int32(addr) | int32(reg)<<8 | int32(f)<<16 }

func UnpackI2C(p int32) (addr, reg, f uint8) { return uint8(p), uint8(p >> 8), uint8(p>>16) & 0x0F }

func I2CMax(f uint8) int32 {
	if f == I2CU8 {
		return 255
	}
	return 65535
}

const (
	I2CDispHD44780 uint8 = 0
	I2CDispSSD1306 uint8 = 1
)

var I2CDispDrivers = []string{"hd44780", "ssd1306"}

func PackI2CDisp(addr, driver, line uint8) int32 {
	return int32(addr) | int32(driver)<<8 | int32(line)<<12
}

func UnpackI2CDisp(p int32) (addr, driver, line uint8) {
	return uint8(p), uint8(p>>8) & 0x0F, uint8(p>>12) & 0x0F
}

func UsesI2C(nodes []Node) bool {
	for _, nd := range nodes {
		if nd.Op == OpI2cRd || nd.Op == OpI2cWr || nd.Op == OpI2cDisp {
			return true
		}
	}
	return false
}
