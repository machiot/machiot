package loopfmt

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"testing"
)

const specPath = "../spec/loop/opcodes.json"

type specFile struct {
	Version int              `json:"version"`
	Limits  map[string]int   `json:"limits"`
	Flags   map[string]uint8 `json:"flags"`
	Ops     []OpInfo         `json:"ops"`
}

func TestOpsMatchSpec(t *testing.T) {
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var s specFile
	if err := dec.Decode(&s); err != nil {
		t.Fatal(err)
	}
	if s.Version != Version {
		t.Errorf("version %d, want %d", s.Version, Version)
	}
	if !slices.Equal(s.Ops, Ops) {
		t.Errorf("ops differ from %s:\n got %+v\nwant %+v", specPath, s.Ops, Ops)
	}
	limits := map[string]int{"nodes": MaxNodes}
	for l, n := range Limits {
		limits[string(l)] = n
	}
	if !maps.Equal(s.Limits, limits) {
		t.Errorf("limits %v, want %v", s.Limits, limits)
	}
	flags := map[string]uint8{
		"pull_mask": FlagPullMask, "pull_up": FlagPullUp, "pull_down": FlagPullDown,
		"up": FlagUp, "down": FlagDown, "fallback": FlagFallback, "raw": FlagRaw, "backlight": FlagBacklight,
	}
	if !maps.Equal(s.Flags, flags) {
		t.Errorf("flags %v, want %v", s.Flags, flags)
	}
}

func TestLookup(t *testing.T) {
	for i, o := range Ops {
		if o.Code != Op(i+1) {
			t.Fatalf("Ops[%d] has code %d, want %d", i, o.Code, i+1)
		}
		got, ok := Lookup(o.Code)
		if !ok || got != o {
			t.Errorf("Lookup(%d) = %+v, %v", o.Code, got, ok)
		}
	}
	for _, op := range []Op{0, Op(len(Ops) + 1), 0xFF} {
		if _, ok := Lookup(op); ok {
			t.Errorf("Lookup(%d) found an opcode", op)
		}
	}
	if o, _ := Lookup(OpTEdge); o.Name != "T_EDGE" || o.Limit != LimitTriggers {
		t.Errorf("OpTEdge = %+v", o)
	}
}

func TestPackI2C(t *testing.T) {
	p := PackI2C(0x48, 0x01, I2CU16BE)
	if p != 0x20148 {
		t.Fatalf("PackI2C = %#x, want 0x20148", p)
	}
	if a, r, f := UnpackI2C(p); a != 0x48 || r != 1 || f != I2CU16BE {
		t.Fatalf("UnpackI2C = %#x %d %d", a, r, f)
	}
	if I2CFormats[I2CS16LE] != "s16le" || len(I2CFormats) != 6 {
		t.Fatalf("I2CFormats = %v", I2CFormats)
	}
	if I2CMax(I2CU8) != 255 || I2CMax(I2CU16LE) != 65535 {
		t.Fatal("I2CMax")
	}
	if UsesI2C([]Node{{Op: OpConst}}) || !UsesI2C([]Node{{Op: OpConst}, {Op: OpI2cWr}}) || !UsesI2C([]Node{{Op: OpI2cDisp}}) {
		t.Fatal("UsesI2C")
	}
	dp := PackI2CDisp(0x27, I2CDispHD44780, 2)
	if a, d, l := UnpackI2CDisp(dp); a != 0x27 || d != I2CDispHD44780 || l != 2 {
		t.Fatalf("UnpackI2CDisp = %#x %d %d", a, d, l)
	}
}

func TestOpByName(t *testing.T) {
	for _, o := range Ops {
		if got, ok := OpByName(o.Name); !ok || got != o.Code {
			t.Errorf("OpByName(%q) = %d, %v", o.Name, got, ok)
		}
	}
	if _, ok := OpByName("NOPE"); ok {
		t.Error("OpByName(NOPE) found an opcode")
	}
}
