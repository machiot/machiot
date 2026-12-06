package loopfmt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/machiot/machiot/profiles"
)

type vecNode = JSONNode

type vecExpect struct {
	Slots  map[string]int32 `json:"slots"`
	Writes [][2]int32       `json:"writes"`
	Events [][2]int32       `json:"events"`
	Telem  *[][2]int32      `json:"telem"`
	I2C    [][2]int32       `json:"i2c"`
}

type vecScan struct {
	T      uint32              `json:"t"`
	Levels map[string]int32    `json:"levels"`
	Fired  map[string]uint8    `json:"fired"`
	Tune   []Tune              `json:"tune"`
	Params [][2]int32          `json:"params"`
	Remote [][3]int32          `json:"remote"`
	Unlink bool                `json:"unlink"`
	I2C    map[string][2]int32 `json:"i2c"`
	Expect vecExpect           `json:"expect"`
}

type vector struct {
	Name  string    `json:"name"`
	Board string    `json:"board"`
	Nodes []vecNode `json:"nodes"`
	Scans []vecScan `json:"scans"`
}

func TestScanVectors(t *testing.T) {
	files, err := filepath.Glob("../spec/loop/scan-*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no vectors: %v", err)
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) { runVector(t, f) })
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("key %q is not a number", s)
	}
	return n
}

func buildNodes(t *testing.T, vn []vecNode) []Node {
	t.Helper()
	nodes, err := buildJSONNodes(vn)
	if err != nil {
		t.Fatal(err)
	}
	return nodes
}

func runVector(t *testing.T, path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var v vector
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	if v.Name == "" || len(v.Scans) == 0 {
		t.Fatal("a vector needs a name and at least one scan")
	}
	prof, err := profiles.Load(v.Board)
	if err != nil {
		t.Fatal(err)
	}
	nodes := buildNodes(t, v.Nodes)
	if err := Validate(nodes, prof); err != nil {
		t.Fatalf("program is not valid: %v", err)
	}
	m := New(nodes)
	levels := map[int32]int32{}
	i2c := map[int]I2CRead{}
	for k, sc := range v.Scans {
		for pin, x := range sc.Levels {
			levels[int32(atoi(t, pin))] = x
		}
		if len(sc.Tune) > 0 {
			if err := m.Tune(sc.Tune); err != nil {
				t.Fatalf("scan %d: %v", k, err)
			}
		}
		for _, pv := range sc.Params {
			if err := m.SetParam(int(pv[0]), pv[1]); err != nil {
				t.Fatalf("scan %d: %v", k, err)
			}
		}
		for _, rv := range sc.Remote {
			if err := m.SetRemote(int(rv[0]), rv[1], rv[2] != 0); err != nil {
				t.Fatalf("scan %d: %v", k, err)
			}
		}
		if sc.Unlink {
			m.Unlink()
		}
		fired := map[int]uint8{}
		for node, f := range sc.Fired {
			n := atoi(t, node)
			if n < 0 || n >= len(nodes) {
				t.Fatalf("scan %d: fired names no node %s", k, node)
			}
			fired[n] = f
		}
		for node, rv := range sc.I2C {
			n := atoi(t, node)
			if n < 0 || n >= len(nodes) || nodes[n].Op != OpI2cRd {
				t.Fatalf("scan %d: i2c names no I2C_RD node %s", k, node)
			}
			r := i2c[n]
			if rv[1] != 0 {
				r.V = rv[0]
			}
			r.OK = rv[1] != 0
			i2c[n] = r
		}
		res := m.Scan(Inputs{Now: sc.T, Levels: levels, Fired: fired, I2C: i2c})
		for slot, want := range sc.Expect.Slots {
			if got := m.Slot(atoi(t, slot)); got != want {
				t.Errorf("scan %d (t=%d): slot %s = %d, want %d", k, sc.T, slot, got, want)
			}
		}
		var writes [][2]int32
		for _, w := range res.Writes {
			writes = append(writes, [2]int32{w.Pin, w.V})
		}
		if !slices.Equal(writes, sc.Expect.Writes) {
			t.Errorf("scan %d (t=%d): writes %v, want %v", k, sc.T, writes, sc.Expect.Writes)
		}
		var events [][2]int32
		for _, e := range res.Events {
			events = append(events, [2]int32{int32(e.Node), e.V})
		}
		if !slices.Equal(events, sc.Expect.Events) {
			t.Errorf("scan %d (t=%d): events %v, want %v", k, sc.T, events, sc.Expect.Events)
		}
		var i2cw [][2]int32
		for _, e := range res.I2C {
			i2cw = append(i2cw, [2]int32{int32(e.Node), e.V})
		}
		if !slices.Equal(i2cw, sc.Expect.I2C) {
			t.Errorf("scan %d (t=%d): i2c %v, want %v", k, sc.T, i2cw, sc.Expect.I2C)
		}
		if sc.Expect.Telem != nil {
			var telem [][2]int32
			for _, e := range m.Telem() {
				telem = append(telem, [2]int32{int32(e.Node), e.V})
			}
			if !slices.Equal(telem, *sc.Expect.Telem) {
				t.Errorf("scan %d (t=%d): telem %v, want %v", k, sc.T, telem, *sc.Expect.Telem)
			}
		}
	}
}

const vectorSrcDir = "../firmware/test/test_native/loop_vectors"

// TestVectorSources generates every scan vector's C++; the native runner runs them.
// go test ./loopfmt -run TestVectorSources -update rewrites them.
func TestVectorSources(t *testing.T) {
	files, err := filepath.Glob("../spec/loop/scan-*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no vectors: %v", err)
	}
	want := map[string][]byte{}
	var decls, rows strings.Builder
	for _, f := range files {
		stem := strings.TrimSuffix(filepath.Base(f), ".json")
		ns := strings.ReplaceAll(stem, "-", "_")
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var v vector
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		src, _, err := Generate(Program{Nodes: buildNodes(t, v.Nodes), Namespace: "iot::loop::vec::" + ns})
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		want[stem+".cpp"] = src
		fmt.Fprintf(&decls, "namespace %s {\nextern const Meta kMeta;\nvoid restart(Ctx& c);\nvoid run(const Inputs& in, Ctx& c);\n}  // namespace %s\n", ns, ns)
		fmt.Fprintf(&rows, "    {\"%s\", &iot::loop::vec::%s::kMeta, iot::loop::vec::%s::restart, iot::loop::vec::%s::run},\n", stem, ns, ns, ns)
	}
	raw, err := os.ReadFile("../spec/loop/device-loop.json")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := ParseNodes(raw)
	if err != nil {
		t.Fatal(err)
	}
	src, _, err := Generate(Program{Nodes: dev, Namespace: "iot::loop::gen"})
	if err != nil {
		t.Fatal(err)
	}
	want["gen.cpp"] = src // the native build's iot::loop::gen: the runtime tests and protocol vectors run it

	index := fmt.Sprintf("// Code generated by TestVectorSources in loopfmt; DO NOT EDIT.\n#include \"index.h\"\n\n"+
		"namespace iot {\nnamespace loop {\nnamespace vec {\n%s}  // namespace vec\n}  // namespace loop\n}  // namespace iot\n\n"+
		"namespace testsupport {\nconst LoopVector kLoopVectors[] = {\n%s};\nconst uint8_t kLoopVectorCount = %d;\n}  // namespace testsupport\n",
		decls.String(), rows.String(), len(files))
	want["index.cpp"] = []byte(strings.ReplaceAll(index, "\n", "\r\n"))
	if *update {
		old, _ := filepath.Glob(filepath.Join(vectorSrcDir, "*.cpp"))
		for _, f := range old {
			if err := os.Remove(f); err != nil {
				t.Fatal(err)
			}
		}
		for name, src := range want {
			if err := os.WriteFile(filepath.Join(vectorSrcDir, name), src, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, _ := filepath.Glob(filepath.Join(vectorSrcDir, "*.cpp"))
	if len(got) != len(want) {
		t.Fatalf("%d generated files, want %d: go test ./loopfmt -run TestVectorSources -update", len(got), len(want))
	}
	lf := func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }
	for name, src := range want {
		have, err := os.ReadFile(filepath.Join(vectorSrcDir, name))
		if err != nil || !bytes.Equal(lf(have), lf(src)) {
			t.Errorf("%s is stale: go test ./loopfmt -run TestVectorSources -update", name)
		}
	}
}
