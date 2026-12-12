package loops

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/server/internal/msg"
)

type Graph struct {
	Nodes []GraphNode `json:"nodes"`
	Wires []Wire      `json:"wires"`
}

type GraphNode struct {
	ID     string                     `json:"id"`
	Type   string                     `json:"type"`
	Params map[string]json.RawMessage `json:"params"`
	Label  string                     `json:"label"`
	X      float64                    `json:"x"`
	Y      float64                    `json:"y"`
}

type Wire struct {
	From string `json:"from"`
	To   string `json:"to"`
	Port int    `json:"port"`
}

type Source struct {
	Device string `json:"device"`
	Pin    *int   `json:"pin,omitempty"`
	Emit   string `json:"emit,omitempty"`
}

func (g *Graph) UnmarshalJSON(raw []byte) error {
	type plain Graph
	return msg.StrictUnmarshalReject(raw, (*plain)(g))
}

func (n *GraphNode) UnmarshalJSON(raw []byte) error {
	type plain GraphNode
	return msg.StrictUnmarshalReject(raw, (*plain)(n))
}

func (w *Wire) UnmarshalJSON(raw []byte) error {
	type plain Wire
	return msg.StrictUnmarshalReject(raw, (*plain)(w))
}

func (s *Source) UnmarshalJSON(raw []byte) error {
	type plain Source
	return msg.StrictUnmarshalReject(raw, (*plain)(s))
}

func ParseGraph(raw []byte) (Graph, error) {
	var g Graph
	err := json.Unmarshal(raw, &g)
	return g, err
}

type Error struct {
	Node   string `json:"node,omitempty"`
	Reason string `json:"reason"`
	Msg    string `json:"msg"`
}

type Errors []Error

func (es Errors) Error() string {
	parts := make([]string, len(es))
	for i, e := range es {
		parts[i] = e.Msg
		if e.Node != "" {
			parts[i] = "node " + e.Node + ": " + e.Msg
		}
	}
	return strings.Join(parts, "; ")
}

var byName = func() map[string]loopfmt.OpInfo {
	m := make(map[string]loopfmt.OpInfo, len(loopfmt.Ops))
	for _, o := range loopfmt.Ops {
		m[o.Name] = o
	}
	return m
}()

type Input struct {
	Pin    int32 `json:"pin"`
	Analog bool  `json:"analog"`
}

func InputsOf(g Graph) []Input {
	out := []Input{}
	for _, gn := range g.Nodes {
		info := byName[gn.Type]
		if info.Pin != loopfmt.PinDin && info.Pin != loopfmt.PinAin {
			continue
		}
		var p int32
		if json.Unmarshal(gn.Params["pin"], &p) != nil || slices.ContainsFunc(out, func(in Input) bool { return in.Pin == p }) {
			continue
		}
		out = append(out, Input{Pin: p, Analog: info.Pin == loopfmt.PinAin})
	}
	return out
}

func invalid(node, format string, a ...any) Error {
	return Error{Node: node, Reason: "invalid", Msg: fmt.Sprintf(format, a...)}
}

func check(g Graph) ([][3]int, Errors) {
	if len(g.Nodes) == 0 {
		return nil, Errors{invalid("", "a loop needs at least one node")}
	}
	if len(g.Nodes) > loopfmt.MaxNodes {
		return nil, Errors{invalid("", "a loop has at most %d nodes, this one has %d", loopfmt.MaxNodes, len(g.Nodes))}
	}
	var errs Errors
	index := make(map[string]int, len(g.Nodes))
	for i, gn := range g.Nodes {
		_, dup := index[gn.ID]
		switch {
		case gn.ID == "":
			errs = append(errs, invalid("", "node %d has no id", i))
		case dup:
			errs = append(errs, invalid(gn.ID, "duplicate node id"))
		default:
			index[gn.ID] = i
		}
		if _, ok := byName[gn.Type]; !ok {
			errs = append(errs, Error{Node: gn.ID, Reason: "unsupported", Msg: fmt.Sprintf("unknown node type %q", gn.Type)})
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	srcs := make([][3]int, len(g.Nodes))
	for i := range srcs {
		srcs[i] = [3]int{-1, -1, -1}
	}
	for w, wire := range g.Wires {
		from, okFrom := index[wire.From]
		to, okTo := index[wire.To]
		switch {
		case !okFrom:
			errs = append(errs, invalid("", "wire %d joins unknown node %q", w, wire.From))
		case !okTo:
			errs = append(errs, invalid("", "wire %d joins unknown node %q", w, wire.To))
		case wire.Port < 0 || wire.Port >= byName[g.Nodes[to].Type].In+byName[g.Nodes[to].Type].Opt:
			errs = append(errs, invalid(wire.To, "has no input %d", wire.Port))
		case srcs[to][wire.Port] >= 0:
			errs = append(errs, invalid(wire.To, "input %d is wired twice", wire.Port))
		default:
			srcs[to][wire.Port] = from
		}
	}
	for i, gn := range g.Nodes {
		for p := 0; p < byName[gn.Type].In; p++ {
			if srcs[i][p] < 0 {
				errs = append(errs, invalid(gn.ID, "input %d is not connected", p))
			}
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return srcs, nil
}
