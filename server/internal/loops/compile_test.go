package loops

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/machiot/machiot/profiles"
)

func esp32(t *testing.T) profiles.Profile {
	t.Helper()
	p, err := profiles.Load("esp32-devkit")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func compileJSON(t *testing.T, raw string) (Compiled, Errors) {
	t.Helper()
	g, err := ParseGraph([]byte(raw))
	if err != nil {
		t.Fatalf("ParseGraph: %v", err)
	}
	c, err := Compile(g, esp32(t))
	var es Errors
	if err != nil && !errors.As(err, &es) {
		t.Fatalf("Compile: %v", err)
	}
	return c, es
}

func TestCompileGolden(t *testing.T) {
	c, es := compileJSON(t, `{"nodes":[
		{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":1}},
		{"id":"door","type":"DIN","params":{"pin":4}}],
		"wires":[{"from":"door","to":"lamp","port":0}]}`)
	if len(es) > 0 {
		t.Fatal(es)
	}
	if len(c.Nodes) != 2 || c.SourceID == 0 || !reflect.DeepEqual(c.Slots, map[string]int{"door": 0, "lamp": 1}) {
		t.Fatalf("nodes %d, source %08x, slots %v", len(c.Nodes), c.SourceID, c.Slots)
	}
}

func TestCompileLinks(t *testing.T) {
	c, es := compileJSON(t, `{"nodes":[
		{"id":"set","type":"PARAM","params":{"name":"setpoint","default":30,"min":0,"max":100}},
		{"id":"far","type":"REMOTE","params":{"source":{"device":"dev-b","pin":4}}},
		{"id":"hot","type":"GT"},
		{"id":"ev","type":"EMIT_EVT","params":{"name":"door"}},
		{"id":"tm","type":"EMIT_TELEM","params":{"name":"level"}}],
		"wires":[{"from":"far","to":"hot","port":0},{"from":"set","to":"hot","port":1},
		         {"from":"hot","to":"ev","port":0},{"from":"far","to":"tm","port":0}]}`)
	if len(es) > 0 {
		t.Fatal(es)
	}
	pin := 4
	if want := []Param{{Name: "setpoint", Node: "set", Default: 30, Min: 0, Max: 100}}; !reflect.DeepEqual(c.Params, want) {
		t.Errorf("Params = %+v", c.Params)
	}
	if want := []Remote{{Index: 0, Node: "far", Source: Source{Device: "dev-b", Pin: &pin}}}; !reflect.DeepEqual(c.Remotes, want) {
		t.Errorf("Remotes = %+v", c.Remotes)
	}
	if want := []Emit{{Node: "ev", Slot: 3, Name: "door"}, {Node: "tm", Slot: 4, Name: "level", Telem: true}}; !reflect.DeepEqual(c.Emits, want) {
		t.Errorf("Emits = %+v", c.Emits)
	}
	// the device sends each emit under its name, not loop.<slot>
	if s := string(c.Source); !strings.Contains(s, `"door",`) || !strings.Contains(s, `"level",`) || !strings.Contains(s, "kNodes, kNames, gP}") {
		t.Errorf("names missing from the source:\n%s", s)
	}
}

func TestCompileErrors(t *testing.T) {
	cases := []struct {
		name, graph string
		want        []string // node|reason
	}{
		{"shape first", `{"nodes":[{"id":"a","type":"NOT"}],"wires":[]}`, []string{"a|invalid"}},
		{"bad param", `{"nodes":[{"id":"a","type":"DIN","params":{}}],"wires":[]}`, []string{"a|invalid"}},
		{"duplicate param name", `{"nodes":[
			{"id":"p","type":"PARAM","params":{"name":"x","default":1,"min":0,"max":2}},
			{"id":"q","type":"PARAM","params":{"name":"x","default":1,"min":0,"max":2}}],"wires":[]}`, []string{"q|invalid"}},
		{"duplicate emit name", `{"nodes":[{"id":"one","type":"CONST","params":{"value":1}},
			{"id":"e","type":"EMIT_EVT","params":{"name":"x"}},{"id":"f","type":"EMIT_TELEM","params":{"name":"x"}}],
			"wires":[{"from":"one","to":"e","port":0},{"from":"one","to":"f","port":0}]}`, []string{"f|invalid"}},
		{"bad emit name", `{"nodes":[{"id":"one","type":"CONST","params":{"value":1}},{"id":"e","type":"EMIT_EVT","params":{"name":"Door"}}],
			"wires":[{"from":"one","to":"e","port":0}]}`, []string{"e|invalid"}},
		{"reserved pin", `{"nodes":[{"id":"a","type":"DIN","params":{"pin":6}}],"wires":[]}`, []string{"a|reserved_pin"}},
		{"input-only pin", `{"nodes":[{"id":"one","type":"CONST","params":{"value":1}},{"id":"out","type":"DOUT","params":{"pin":34}}],
			"wires":[{"from":"one","to":"out","port":0}]}`, []string{"out|input_only"}},
		{"param default outside range", `{"nodes":[{"id":"p","type":"PARAM","params":{"name":"x","default":9,"min":0,"max":2}}],"wires":[]}`,
			[]string{"p|invalid"}},
	}
	for _, tc := range cases {
		_, es := compileJSON(t, tc.graph)
		var got []string
		for _, e := range es {
			got = append(got, e.Node+"|"+e.Reason)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q (%v), want %q", tc.name, got, es, tc.want)
		}
	}
}

func TestCompileNeedsLoopCap(t *testing.T) {
	prof := esp32(t)
	prof.Caps = slices.DeleteFunc(slices.Clone(prof.Caps), func(c string) bool { return c == "loop" })
	g, err := ParseGraph([]byte(`{"nodes":[{"id":"lamp","type":"DOUT","params":{"pin":2}}],"wires":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	var es Errors
	if _, err := Compile(g, prof); !errors.As(err, &es) || len(es) != 1 || es[0].Reason != "unsupported" {
		t.Fatalf("Compile = %v, want one unsupported error", err)
	}
}

func TestCompileIDLandsInKMeta(t *testing.T) {
	c, es := compileJSON(t, `{"nodes":[
		{"id":"lamp","type":"DOUT","label":"Lamp","params":{"pin":2,"fail_safe":1}},
		{"id":"door","type":"DIN","label":"0x00000000","params":{"pin":4}}],
		"wires":[{"from":"door","to":"lamp","port":0}]}`)
	if len(es) > 0 {
		t.Fatal(es)
	}
	if want := fmt.Sprintf("kMeta = {0x%08X,", c.SourceID); !strings.Contains(string(c.Source), want) {
		t.Fatalf("kMeta lacks SourceID %08x", c.SourceID)
	}
}

func TestCompileWritesSource(t *testing.T) {
	c, es := compileJSON(t, `{"nodes":[
		{"id":"lamp","type":"DOUT","label":"Lamp","params":{"pin":2,"fail_safe":1}},
		{"id":"door","type":"DIN","label":"Door","params":{"pin":4}}],
		"wires":[{"from":"door","to":"lamp","port":0}]}`)
	if len(es) > 0 {
		t.Fatal(es)
	}
	src := string(c.Source)
	for _, want := range []string{
		"namespace iot::loop::gen {",
		"const int32_t n0 = in.value[0]; trace(c, 0, n0);  // DIN Door",
		"const int32_t n1 = op::dout(s.n1, c, 1, 2, n0); trace(c, 1, n1);  // DOUT Lamp",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("source lacks %q:\n%s", want, src)
		}
	}
	if c.SourceID == 0 || !strings.Contains(src, fmt.Sprintf("0x%08X", c.SourceID)) {
		t.Fatalf("source id %08x not in the source", c.SourceID)
	}
}

func TestCompileI2CDisp(t *testing.T) {
	c, es := compileJSON(t, `{"nodes":[
		{"id":"btn","type":"DIN","params":{"pin":4,"pull":"up"}},
		{"id":"rst","type":"DIN","params":{"pin":5,"pull":"up"}},
		{"id":"cnt","type":"CTU","params":{"limit":9999}},
		{"id":"lcd","type":"I2C_DISP","params":{"driver":"hd44780","addr":39,"line":0,"prefix":"Count: "}}],
		"wires":[{"from":"btn","to":"cnt","port":0},{"from":"rst","to":"cnt","port":1},{"from":"cnt","to":"lcd","port":0}]}`)
	if len(es) > 0 {
		t.Fatal(es)
	}
	src := string(c.Source)
	for _, want := range []string{"lcdInit(", "lcdStep(", "0x43U, 0x6FU, 0x75U, 0x6EU, 0x74U, 0x3AU, 0x20U"} {
		if !strings.Contains(src, want) {
			t.Errorf("source lacks %q", want)
		}
	}
}
