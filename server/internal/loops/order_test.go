package loops

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// flat renders errors as node|reason|msg for comparison.
func flat(es Errors) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, e.Node+"|"+e.Reason+"|"+e.Msg)
	}
	return out
}

func shape(t *testing.T, raw string) ([]int, Errors) {
	t.Helper()
	g, err := ParseGraph([]byte(raw))
	if err != nil {
		t.Fatalf("ParseGraph: %v", err)
	}
	srcs, es := check(g)
	if len(es) > 0 {
		return nil, es
	}
	return order(g, srcs)
}

func TestShapeErrors(t *testing.T) {
	cases := []struct {
		name, graph string
		want        []string
	}{
		{"empty", `{"nodes":[],"wires":[]}`, []string{"|invalid|a loop needs at least one node"}},
		{"no id", `{"nodes":[{"id":"","type":"CONST"}],"wires":[]}`, []string{"|invalid|node 0 has no id"}},
		{"duplicate id", `{"nodes":[{"id":"a","type":"CONST"},{"id":"a","type":"CONST"}],"wires":[]}`,
			[]string{"a|invalid|duplicate node id"}},
		{"unknown type", `{"nodes":[{"id":"a","type":"LATCH"}],"wires":[]}`,
			[]string{`a|unsupported|unknown node type "LATCH"`}},
		{"unknown wire end", `{"nodes":[{"id":"a","type":"CONST"}],"wires":[{"from":"a","to":"z","port":0}]}`,
			[]string{`|invalid|wire 0 joins unknown node "z"`}},
		{"no such input", `{"nodes":[{"id":"a","type":"CONST"},{"id":"b","type":"NOT"}],"wires":[{"from":"a","to":"b","port":0},{"from":"a","to":"b","port":1}]}`,
			[]string{"b|invalid|has no input 1"}},
		{"negative port", `{"nodes":[{"id":"a","type":"CONST"},{"id":"b","type":"NOT"}],"wires":[{"from":"a","to":"b","port":-1}]}`,
			[]string{"b|invalid|has no input -1", "b|invalid|input 0 is not connected"}},
		{"wired twice", `{"nodes":[{"id":"a","type":"CONST"},{"id":"b","type":"NOT"}],"wires":[{"from":"a","to":"b","port":0},{"from":"a","to":"b","port":0}]}`,
			[]string{"b|invalid|input 0 is wired twice"}},
		{"not connected", `{"nodes":[{"id":"a","type":"NOT"}],"wires":[]}`,
			[]string{"a|invalid|input 0 is not connected"}},
		{"self wire", `{"nodes":[{"id":"a","type":"NOT"}],"wires":[{"from":"a","to":"a","port":0}]}`,
			[]string{"a|invalid|" + cycleMsg}},
		{"cycle with a tail", `{"nodes":[{"id":"a","type":"NOT"},{"id":"b","type":"NOT"},{"id":"c","type":"NOT"}],"wires":[{"from":"b","to":"a","port":0},{"from":"a","to":"b","port":0},{"from":"a","to":"c","port":0}]}`,
			[]string{"a|invalid|" + cycleMsg, "b|invalid|" + cycleMsg}},
	}
	for _, tc := range cases {
		_, es := shape(t, tc.graph)
		if got := flat(es); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

func TestTooManyNodes(t *testing.T) {
	nodes := make([]string, 65)
	for i := range nodes {
		nodes[i] = fmt.Sprintf(`{"id":"n%d","type":"CONST"}`, i)
	}
	_, es := shape(t, `{"nodes":[`+strings.Join(nodes, ",")+`],"wires":[]}`)
	if got := flat(es); !slices.Equal(got, []string{"|invalid|a loop has at most 64 nodes, this one has 65"}) {
		t.Fatalf("got %q", got)
	}
}

func TestOrder(t *testing.T) {
	// d ← c ← a, c ← b; b listed last. Ties go in graph order.
	seq, es := shape(t, `{"nodes":[{"id":"d","type":"NOT"},{"id":"c","type":"AND"},{"id":"a","type":"CONST"},{"id":"b","type":"CONST"}],
		"wires":[{"from":"c","to":"d","port":0},{"from":"a","to":"c","port":0},{"from":"b","to":"c","port":1}]}`)
	if len(es) > 0 {
		t.Fatal(es)
	}
	if want := []int{2, 3, 1, 0}; !slices.Equal(seq, want) {
		t.Fatalf("order = %v, want %v", seq, want)
	}
	// An optional input (AND in2) may stay unwired.
	if _, es := shape(t, `{"nodes":[{"id":"a","type":"CONST"},{"id":"c","type":"AND"}],"wires":[{"from":"a","to":"c","port":0},{"from":"a","to":"c","port":1},{"from":"a","to":"c","port":2}]}`); len(es) > 0 {
		t.Fatal(es)
	}
}
