package loopfmt

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/machiot/machiot/profiles"
)

// n builds a node; inputs not given are Unused.
func n(op Op, flags uint8, p0, p1 int32, in ...uint8) Node {
	x := Node{Op: op, Flags: flags, In: none, P: [2]int32{p0, p1}}
	copy(x.In[:], in)
	return x
}

func esp32(t *testing.T) profiles.Profile {
	t.Helper()
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// messages returns each error's text, or nil for a valid program.
func messages(t *testing.T, err error) []string {
	t.Helper()
	if err == nil {
		return nil
	}
	var es Errors
	if !errors.As(err, &es) {
		t.Fatalf("error %v is not Errors", err)
	}
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Error()
	}
	return out
}

type vcase struct {
	name string
	prog []Node
	want []string
}

func runCases(t *testing.T, cases []vcase) {
	t.Helper()
	p := esp32(t)
	for _, tc := range cases {
		if got := messages(t, Validate(tc.prog, p)); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

func TestValidateOK(t *testing.T) {
	prog := []Node{
		n(OpDin, FlagPullUp, 4, 0),                       // 0
		n(OpTon, 0, 50, 0, 0),                            // 1
		n(OpParam, 0, 30, Pack16(0, 100)),                // 2
		n(OpAin, 0, 34, 0),                               // 3
		n(OpGt, 0, 0, 0, 3, 2),                           // 4
		n(OpAnd, 0, 0, 0, 1, 4),                          // 5
		n(OpDout, 0, 2, 0, 5),                            // 6
		n(OpRemote, FlagFallback, 7, 0),                  // 7
		n(OpRemoteOk, 0, 0, 0, 7),                        // 8
		n(OpEmitEvt, 0, 0, 0, 8),                         // 9
		n(OpTEdge, FlagPullUp|FlagUp, 4, 0),              // 10: pin 4 again, same mode
		n(OpTThresh, FlagUp|FlagDown, 34, 2000),          // 11: pin 34 again, same mode
		n(OpCtu, 0, 10, 0, 10),                           // 12: reset input left out
		n(OpMap, 0, Pack16(0, 4095), Pack16(1000, 0), 3), // 13: reversed output range
	}
	if err := Validate(prog, esp32(t)); err != nil {
		t.Fatal(err)
	}
}

func TestValidateStructure(t *testing.T) {
	c := n(OpConst, 0, 1, 0)
	runCases(t, []vcase{
		{"empty", nil, []string{"a loop has 1 to 64 nodes, not 0"}},
		{"opcode 0", []Node{n(0, 0, 0, 0)}, []string{"node 0: unknown opcode 0"}},
		{"opcode 40", []Node{n(40, 0, 0, 0)}, []string{"node 0: unknown opcode 40"}},
		{"missing input", []Node{c, n(OpNot, 0, 0, 0)}, []string{"node 1: input 0 is not connected"}},
		{"forward input", []Node{c, n(OpNot, 0, 0, 0, 1)},
			[]string{"node 1: input 0 must come from an earlier node, not node 1"}},
		{"extra input", []Node{c, n(OpNot, 0, 0, 0, 0, 0)}, []string{"node 1: input 1 must be unused (0xFF)"}},
		{"optional third input", []Node{c, c, c, n(OpAnd, 0, 0, 0, 0, 1, 2)}, nil},
		{"remote ok without remote", []Node{c, n(OpRemoteOk, 0, 0, 0, 0)},
			[]string{"node 1: input 0 must be a REMOTE node"}},
		{"flag not allowed", []Node{n(OpConst, 0x01, 1, 0)}, []string{"node 0: flags 0x01 not allowed"}},
		{"pull up and down", []Node{n(OpDin, 0x03, 4, 0)}, []string{"node 0: pull must be none, up or down"}},
		{"edge without direction", []Node{n(OpTEdge, 0, 4, 0)}, []string{"node 0: choose up, down or both"}},
	})
}

func TestValidateTooManyNodes(t *testing.T) {
	prog := make([]Node, MaxNodes+1)
	for i := range prog {
		prog[i] = n(OpConst, 0, 0, 0)
	}
	runCases(t, []vcase{{"65 nodes", prog, []string{"a loop has 1 to 64 nodes, not 65"}}})
}

func TestValidateParams(t *testing.T) {
	c := n(OpConst, 0, 1, 0)
	runCases(t, []vcase{
		{"unused param", []Node{n(OpTBoot, 0, 0, 7)}, []string{"node 0: p1 must be 0"}},
		{"dout fail-safe", []Node{c, n(OpDout, 0, 2, 2, 0)}, []string{"node 1: fail-safe level must be 0 or 1"}},
		{"clamp range", []Node{c, n(OpClamp, 0, 10, 5, 0)}, []string{"node 1: lo 10 is above hi 5"}},
		{"hyst range", []Node{c, n(OpHyst, 0, 3, 2, 0)}, []string{"node 1: lo 3 is above hi 2"}},
		{"timer zero", []Node{c, n(OpTon, 0, 0, 0, 0)}, []string{"node 1: time must be at least 1 ms"}},
		{"tick negative", []Node{n(OpTTick, 0, -5, 0)}, []string{"node 0: time must be at least 1 ms"}},
		{"counter limit", []Node{c, n(OpCtu, 0, 0, 0, 0)}, []string{"node 1: upper limit must be at least 1"}},
		{"param range", []Node{n(OpParam, 0, 0, Pack16(5, 1))}, []string{"node 0: min 5 is above max 1"}},
		{"param default", []Node{n(OpParam, 0, 200, Pack16(0, 100))},
			[]string{"node 0: default 200 is outside 0..100"}},
	})
}

func TestValidateLimits(t *testing.T) {
	var prog []Node
	for range 9 {
		prog = append(prog, n(OpParam, 0, 0, 0))
	}
	for range 5 {
		prog = append(prog, n(OpEmitTelem, 0, 0, 0, 0))
	}
	for range 17 {
		prog = append(prog, n(OpTEdge, FlagUp, 4, 0))
	}
	runCases(t, []vcase{{"limits", prog, []string{
		"too many PARAM nodes: 9, at most 8",
		"too many EMIT_EVT and EMIT_TELEM nodes: 5, at most 4",
		"too many T_EDGE and T_THRESH nodes: 17, at most 16",
	}}})
}

func TestValidatePins(t *testing.T) {
	c := n(OpConst, 0, 1, 0)
	runCases(t, []vcase{
		{"no such pin", []Node{n(OpDin, 0, 99, 0)}, []string{"node 0: pin 99 does not exist on esp32-devkit"}},
		{"reserved", []Node{n(OpDin, 0, 6, 0)}, []string{"node 0: pin 6 is reserved: connected to SPI flash"}},
		{"input-only pin", []Node{c, n(OpDout, 0, 34, 0, 0)}, []string{"node 1: pin 34 cannot be output"}},
		{"no adc", []Node{n(OpAin, 0, 4, 0)}, []string{"node 0: pin 4 cannot be adc"}},
		{"read and drive", []Node{n(OpDin, 0, 4, 0), n(OpDout, 0, 4, 0, 0)},
			[]string{"node 1: pin 4 is already input (node 0)"}},
		{"two pulls", []Node{n(OpDin, FlagPullUp, 4, 0), n(OpTEdge, FlagUp, 4, 0)},
			[]string{"node 1: pin 4 is already input_pullup (node 0)"}},
		{"two drivers", []Node{c, n(OpDout, 0, 2, 0, 0), n(OpDout, 0, 2, 0, 0)},
			[]string{"node 2: pin 2 is already driven by node 1"}},
		{"pwm frequency", []Node{c, n(OpPwm, 0, 4, 50000, 0)},
			[]string{"node 1: frequency 50000 Hz is outside 1..40000"}},
		{"pwm default frequency", []Node{c, n(OpPwm, 0, 4, 0, 0)}, nil},
	})
}

func TestPinMode(t *testing.T) {
	for _, tc := range []struct {
		nd   Node
		want string
	}{
		{n(OpDin, 0, 4, 0), "input"},
		{n(OpDin, FlagPullUp, 4, 0), "input_pullup"},
		{n(OpTEdge, FlagPullDown|FlagUp, 4, 0), "input_pulldown"},
		{n(OpAin, 0, 34, 0), "adc"},
		{n(OpTThresh, FlagUp, 34, 1), "adc"},
		{n(OpDout, 0, 2, 0, 0), "output"},
		{n(OpPwm, 0, 2, 0, 0), "pwm"},
		{n(OpConst, 0, 2, 0), ""},
		{n(0, 0, 2, 0), ""},
	} {
		if got := PinMode(tc.nd); got != tc.want {
			t.Errorf("PinMode(%+v) = %q, want %q", tc.nd, got, tc.want)
		}
	}
}

func TestValidateReasons(t *testing.T) {
	c := n(OpConst, 0, 1, 0)
	cases := []struct {
		name  string
		nodes []Node
		want  string
	}{
		{"unknown opcode", []Node{{Op: 99, In: none}}, "unsupported"},
		{"no such pin", []Node{n(OpDin, 0, 99, 0)}, "invalid"},
		{"reserved", []Node{n(OpDin, 0, 6, 0)}, "reserved_pin"},
		{"input-only pin", []Node{c, n(OpDout, 0, 34, 0, 0)}, "input_only"},
		{"no adc on pin", []Node{n(OpAin, 0, 4, 0)}, "unsupported"},
		{"pwm frequency", []Node{c, n(OpPwm, 0, 4, 50000, 0)}, "out_of_range"},
		{"read and drive", []Node{n(OpDin, 0, 4, 0), n(OpDout, 0, 4, 0, 0)}, "invalid"},
		{"forward input", []Node{n(OpNot, 0, 0, 0, 1), c}, "invalid"},
	}
	p := esp32(t)
	for _, tc := range cases {
		var es Errors
		if !errors.As(Validate(tc.nodes, p), &es) || len(es) == 0 {
			t.Errorf("%s: want errors", tc.name)
			continue
		}
		if es[0].Reason != tc.want {
			t.Errorf("%s: reason %q (%s), want %q", tc.name, es[0].Reason, es[0].Msg, tc.want)
		}
	}
}

func TestNodeErrorJSON(t *testing.T) {
	b, _ := json.Marshal(NodeError{Node: 1, Reason: "input_only", Msg: "pin 34 cannot be output"})
	if want := `{"node":1,"reason":"input_only","msg":"pin 34 cannot be output"}`; string(b) != want {
		t.Fatalf("got %s, want %s", b, want)
	}
}

func TestValidateI2C(t *testing.T) {
	rd := func(flags uint8, addr, reg, f uint8, every int32) Node {
		return n(OpI2cRd, flags, PackI2C(addr, reg, f), every)
	}
	c := n(OpConst, 0, 1, 0)
	runCases(t, []vcase{
		{"ok", []Node{rd(0, 0x48, 0, I2CS16BE, 100), n(OpI2cOk, 0, 0, 0, 0), n(OpI2cWr, FlagRaw, PackI2C(0x20, 0, I2CU8), 0, 1)}, nil},
		{"I2C_OK of a CONST", []Node{c, n(OpI2cOk, 0, 0, 0, 0)}, []string{"node 1: input 0 must be an I2C_RD node"}},
		{"address low", []Node{rd(0, 0x07, 0, I2CU8, 100)}, []string{"node 0: address 0x07 is outside 0x08..0x77"}},
		{"address high", []Node{rd(0, 0x78, 0, I2CU8, 100)}, []string{"node 0: address 0x78 is outside 0x08..0x77"}},
		{"address bit 7", []Node{n(OpI2cRd, 0, 0x48|0x80, 100)}, []string{"node 0: target bits 7 and 20-31 must be 0"}},
		{"high bits", []Node{n(OpI2cRd, 0, 0x48|1<<20, 100)}, []string{"node 0: target bits 7 and 20-31 must be 0"}},
		{"format 6", []Node{rd(0, 0x48, 0, 6, 100)}, []string{"node 0: format 6 is not 0..5"}},
		{"signed write", []Node{c, n(OpI2cWr, 0, PackI2C(0x48, 0, I2CS16BE), 0, 0)}, []string{"node 1: I2C_WR writes u8, u16be or u16le"}},
		{"raw with reg", []Node{rd(FlagRaw, 0x20, 3, I2CU8, 100)}, []string{"node 0: raw mode has no register; set reg to 0"}},
		{"period 9", []Node{rd(0, 0x48, 0, I2CU8, 9)}, []string{"node 0: read period 9 ms is outside 10..60000"}},
		{"period 60001", []Node{rd(0, 0x48, 0, I2CU8, 60001)}, []string{"node 0: read period 60001 ms is outside 10..60000"}},
		{"bus pin", []Node{rd(0, 0x48, 0, I2CU8, 100), n(OpDin, 0, 21, 0)},
			[]string{"node 1: pin 21 is the I2C bus's; a loop with I2C nodes cannot use it"}},
		{"too many", slices.Repeat([]Node{rd(0, 0x48, 0, I2CU8, 100)}, 9),
			[]string{"too many I2C_RD, I2C_WR and I2C_DISP nodes: 9, at most 8"}},
		{"disp ok", []Node{c, n(OpI2cDisp, FlagBacklight, PackI2CDisp(0x27, I2CDispHD44780, 1), 0, 0),
			n(OpI2cDisp, 0, PackI2CDisp(0x3C, I2CDispSSD1306, 7), 0, 0)}, nil},
		{"disp addr", []Node{c, n(OpI2cDisp, 0, PackI2CDisp(0x07, I2CDispHD44780, 0), 0, 0)},
			[]string{"node 1: address 0x07 is outside 0x08..0x77"}},
		{"disp driver", []Node{c, n(OpI2cDisp, 0, PackI2CDisp(0x27, 2, 0), 0, 0)},
			[]string{"node 1: driver 2 is not 0..1"}},
		{"disp lcd line", []Node{c, n(OpI2cDisp, 0, PackI2CDisp(0x27, I2CDispHD44780, 4), 0, 0)},
			[]string{"node 1: HD44780 line 4 is outside 0..3"}},
		{"disp oled line", []Node{c, n(OpI2cDisp, 0, PackI2CDisp(0x3C, I2CDispSSD1306, 8), 0, 0)},
			[]string{"node 1: SSD1306 line 8 is outside 0..7"}},
		{"disp reserved bits", []Node{c, n(OpI2cDisp, 0, 0x27|1<<16, 0, 0)},
			[]string{"node 1: target bits 7 and 16-31 must be 0"}},
		{"disp lcd backlight differs", []Node{c, n(OpI2cDisp, FlagBacklight, PackI2CDisp(0x27, I2CDispHD44780, 0), 0, 0),
			n(OpI2cDisp, 0, PackI2CDisp(0x27, I2CDispHD44780, 1), 0, 0)},
			[]string{"node 2: backlight must match node 1 on the same LCD at 0x27"}},
		{"disp backlight per LCD", []Node{c, n(OpI2cDisp, FlagBacklight, PackI2CDisp(0x27, I2CDispHD44780, 0), 0, 0),
			n(OpI2cDisp, 0, PackI2CDisp(0x26, I2CDispHD44780, 0), 0, 0),
			n(OpI2cDisp, 0, PackI2CDisp(0x3C, I2CDispSSD1306, 0), 0, 0)}, nil},
	})
	// Without I2C nodes the bus pins are ordinary pins.
	runCases(t, []vcase{{"pin 21 without I2C", []Node{n(OpDin, 0, 21, 0)}, nil}})
}

func TestValidateI2CReasons(t *testing.T) {
	p := esp32(t)
	es := Validate([]Node{n(OpI2cRd, 0, PackI2C(0x48, 0, I2CU8), 100), n(OpDin, 0, 22, 0)}, p).(Errors)
	if len(es) != 1 || es[0].Reason != "reserved_pin" {
		t.Fatalf("bus pin: %v, want one reserved_pin", es)
	}
	es = Validate([]Node{n(OpI2cRd, 0, PackI2C(0x07, 0, I2CU8), 100)}, p).(Errors)
	if len(es) != 1 || es[0].Reason != "out_of_range" {
		t.Fatalf("address: %v, want out_of_range", es)
	}
	noBus := p
	noBus.Caps = slices.DeleteFunc(slices.Clone(p.Caps), func(c string) bool { return c == "i2c" })
	noBus.I2C = nil
	es = Validate([]Node{n(OpI2cRd, 0, PackI2C(0x48, 0, I2CU8), 100)}, noBus).(Errors)
	if len(es) != 1 || es[0].Reason != "unsupported" || es[0].Msg != "board esp32-devkit has no I2C bus" {
		t.Fatalf("no bus: %v, want one unsupported", es)
	}
}
