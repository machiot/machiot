package loopfmt

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite generated test files")

var none = [3]uint8{Unused, Unused, Unused}

// An example: an analog level over a setpoint, delayed, drives a pump.
func tank() Program {
	return Program{
		Nodes: []Node{
			{Op: OpAin, In: none, P: [2]int32{4, 0}},
			{Op: OpParam, In: none, P: [2]int32{400, Pack16(0, 1000)}},
			{Op: OpGt, In: [3]uint8{0, 1, Unused}},
			{Op: OpTon, In: [3]uint8{2, Unused, Unused}, P: [2]int32{500, 0}},
			{Op: OpDout, In: [3]uint8{3, Unused, Unused}, P: [2]int32{12, 0}},
		},
		Labels:    []string{"Tank level", "Setpoint", "", "Delay 500ms", "Pump \\ */\n"},
		Namespace: "iot::loop::gen",
	}
}

func TestGenerateGolden(t *testing.T) {
	src, id, err := Generate(tank())
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "codegen", "tank.cpp")
	if *update {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, src, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(src, want) {
		t.Fatalf("%s is stale: go test ./loopfmt -run TestGenerateGolden -update, then review the diff", golden)
	}
	blank := tank()
	blank.Nodes, blank.Labels = Blank(blank.Nodes), nil
	bsrc, _, err := Generate(blank)
	if err != nil {
		t.Fatal(err)
	}
	zero := regexp.MustCompile(`kMeta = \{0x[0-9A-F]{8},`).ReplaceAllString(string(bsrc), "kMeta = {0x00000000,")
	sum := sha256.Sum256([]byte(zero))
	if got := binary.BigEndian.Uint32(sum[:4]); got != id {
		t.Fatalf("id %08x, want sha256 prefix of the blank source %08x", id, got)
	}
	for _, line := range []string{
		"    const int32_t n2 = op::gt(n0, n1); trace(c, 2, n2);  // GT\r\n",
		"    const int32_t n3 = op::ton(s.n3, n2, static_cast<uint32_t>(gP[3][0]), in.nowMs); trace(c, 3, n3);  // TON Delay 500ms\r\n",
		"    const int32_t n4 = op::dout(s.n4, c, 4, 12, n3); trace(c, 4, n4);  // DOUT Pump \\? */\\?\r\n",
		"    op::Timer n3;\r\n",
	} {
		if !strings.Contains(string(src), line) {
			t.Errorf("source lacks %q", line)
		}
	}
	if strings.Contains(string(src), "bit(") {
		t.Error("source calls bit(), a macro on Arduino; the op library names it truth()")
	}
}

// The id lands in kMeta even when a label holds the hole's text, and the label is kept.
func TestIDLandsOnlyInKMeta(t *testing.T) {
	p := tank()
	p.Labels = []string{"0x00000000"}
	src, id, err := Generate(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), fmt.Sprintf("kMeta = {0x%08X,", id)) {
		t.Fatalf("kMeta lacks id %08x", id)
	}
	if !strings.Contains(string(src), "// AIN 0x00000000") {
		t.Error("label 0x00000000 is not in the comment")
	}
}

// A '?' in a label is escaped, so no trigraph (??/ would splice the comment) can form.
func TestLabelIsTrigraphSafe(t *testing.T) {
	p := tank()
	p.Labels = []string{"??/", "é??=", "a\\??/", "tail ??/"}
	src, _, err := Generate(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "??") {
		t.Error("source has ?? that can form a trigraph")
	}
	for _, want := range []string{`// AIN \?\?/`, `// TON tail \?\?/`} {
		if !strings.Contains(string(src), want) {
			t.Errorf("source lacks %q", want)
		}
	}
}

func TestGenerateRejects(t *testing.T) {
	many := make([]Node, MaxNodes+1)
	for i := range many {
		many[i] = Node{Op: OpConst, In: none}
	}
	for name, p := range map[string]Program{
		"empty":            {Namespace: "iot::loop::gen"},
		"too many":         {Nodes: many, Namespace: "iot::loop::gen"},
		"unknown op":       {Nodes: []Node{{Op: 0, In: none}}, Namespace: "iot::loop::gen"},
		"remote_ok":        {Nodes: []Node{{Op: OpConst, In: none}, {Op: OpRemoteOk, In: [3]uint8{0, Unused, Unused}}}, Namespace: "iot::loop::gen"},
		"outside iot loop": {Nodes: []Node{{Op: OpConst, In: none}}, Namespace: "gen"},
	} {
		if _, _, err := Generate(p); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// An emit's name goes into the source unescaped, so only an emit may have one, and only a valid one.
func TestGenerateNames(t *testing.T) {
	emit := []Node{{Op: OpConst, In: none}, {Op: OpEmitTelem, In: [3]uint8{0, Unused, Unused}}}
	src, _, err := Generate(Program{Nodes: emit, Names: []string{"", "tank_level"}, Namespace: "iot::loop::gen"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"kNames[2] = {\n    nullptr,\n    \"tank_level\",\n};", "kNodes, kNames, gP};"} {
		if !strings.Contains(strings.ReplaceAll(string(src), "\r\n", "\n"), want) {
			t.Errorf("source lacks %q:\n%s", want, src)
		}
	}
	for _, names := range [][]string{{"x", ""}, {"", `a"b`}, {"", "Tank"}, {"", strings.Repeat("a", 33)}} {
		if _, _, err := Generate(Program{Nodes: emit, Names: names, Namespace: "iot::loop::gen"}); !errors.Is(err, ErrGenerate) {
			t.Errorf("names %q: err %v", names, err)
		}
	}
}

func TestGenerateI2C(t *testing.T) {
	src, _, err := Generate(Program{Namespace: "iot::loop::test", Nodes: []Node{
		n(OpI2cRd, 0, PackI2C(0x48, 0, I2CS16BE), 100),
		n(OpI2cOk, 0, 0, 0, 0),
		n(OpI2cWr, 0, PackI2C(0x48, 1, I2CU16BE), 0, 0),
		n(OpI2cWr, FlagRaw, PackI2C(0x20, 0, I2CU8), 0, 0),
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"const int32_t n0 = in.value[0];",
		"const int32_t n1 = op::boolv(in.ok[0]);",
		"const int32_t n2 = op::i2cw(s.n2, c, 2, n0, 65535);",
		"const int32_t n3 = op::i2cw(s.n3, c, 3, n0, 255);",
		"    op::Out n2;\r\n",
		"    c.out.i2cCount = 0;\r\n",
		"    c.out.raw.len = 0;\r\n",
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("source lacks %q", want)
		}
	}
}

func TestGenerateI2CDisp(t *testing.T) {
	src, _, err := Generate(Program{
		Namespace: "iot::loop::test",
		Nodes: []Node{
			n(OpConst, 0, 42, 0),
			n(OpI2cDisp, FlagBacklight, PackI2CDisp(0x27, I2CDispHD44780, 0), 0, 0),
			n(OpI2cDisp, 0, PackI2CDisp(0x3C, I2CDispSSD1306, 2), 0, 0),
		},
		Prefixes: []string{"", "Count: ", "Cnt: "},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"DispBus dispBus[2];",
		"uint8_t dispActive;",
		"uint8_t dispYield;",
		"dispRun(s.n1, s.dispBus[0], s.dispActive, s.dispYield, 2U, 0x27U, in, c.out, n0,",
		"DispNode n1;",
		"DispNode n2;",
		"void lcdInit(",
		"void oledInit(",
		"kDispPre1",
		"kDispPre2",
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("source lacks %q", want)
		}
	}
}

// A tune or a relabel keeps the id: the device needs loop.tune, not a build.
func TestIDIgnoresTunablesAndLabels(t *testing.T) {
	_, id, err := Generate(tank())
	if err != nil {
		t.Fatal(err)
	}
	p := tank()
	p.Labels = nil
	for i, n := range p.Nodes {
		if Tunable(n.Op)&1 != 0 {
			p.Nodes[i].P[0]++
		}
	}
	_, id2, err := Generate(p)
	if err != nil {
		t.Fatal(err)
	}
	if id2 != id {
		t.Errorf("tuned id %08x, want %08x", id2, id)
	}
	p.Nodes[len(p.Nodes)-1].In[0] = 0 // rewire: a build
	if _, id3, _ := Generate(p); id3 == id {
		t.Error("a rewire kept the id")
	}
}
