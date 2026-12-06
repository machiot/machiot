package loops

import (
	"errors"
	"fmt"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/msg"
)

// Compiled is a graph lowered to nodes for one board.
type Compiled struct {
	Nodes    []loopfmt.Node // in slot order; the bus check and pins column read them
	Source   []byte         // the loop as C++ over iot_loop_lib.h, built into firmware by fwbuild
	SourceID uint32         // hello.loop.id of a device running Source, or Source with other Tune
	Tune     []loopfmt.Tune // the tunable params: loop.tune sets them without a build
	Slots    map[string]int // graph id → slot: event n, which the relay routes by
	Params   []Param        // in PARAM order: the loop.param index
	Remotes  []Remote       // in REMOTE order: the loop.in index
	Emits    []Emit
	Warnings Errors // set by the service: cross-device cycles
}

// Param is one PARAM node; REST addresses it by Name.
type Param struct {
	Name, Node        string
	Default, Min, Max int32
}

// Remote is one REMOTE node and the value relayed into it (loop_links).
type Remote struct {
	Index  int
	Node   string
	Source Source
}

// Emit is one EMIT_EVT or EMIT_TELEM node.
type Emit struct {
	Node  string
	Slot  int
	Name  string // the telemetry key the device sends it under
	Telem bool
}

// Compile turns a graph into nodes for prof: shape checks, topological
// order, params, then loopfmt.Validate. A bad graph returns Errors
// naming graph node ids; it stops at the first phase that fails.
func Compile(g Graph, prof profiles.Profile) (Compiled, error) {
	if !prof.HasCap("loop") {
		return Compiled{}, Errors{{Reason: string(msg.ReasonUnsupported), Msg: fmt.Sprintf("board %s has no loop capability", prof.ID)}}
	}
	srcs, errs := check(g)
	if len(errs) > 0 {
		return Compiled{}, errs
	}
	seq, errs := order(g, srcs)
	if len(errs) > 0 {
		return Compiled{}, errs
	}
	slot := make([]int, len(g.Nodes)) // graph index → slot
	for s, i := range seq {
		slot[i] = s
	}
	c := Compiled{Slots: make(map[string]int, len(seq))}
	nodes := make([]loopfmt.Node, len(seq))
	labels := make([]string, len(seq))
	prefixes := make([]string, len(seq))
	emitNames := make([]string, len(seq))
	names := map[string]string{}     // PARAM name → graph id
	emitted := map[string]string{} // emit name → graph id
	for s, i := range seq {
		gn := g.Nodes[i]
		info := byName[gn.Type]
		l, es := lower(gn, info)
		errs = append(errs, es...)
		for p, src := range srcs[i] {
			if src >= 0 {
				l.node.In[p] = uint8(slot[src])
			}
		}
		nodes[s] = l.node
		labels[s] = gn.Label
		prefixes[s] = l.prefix
		c.Slots[gn.ID] = s
		switch info.Code {
		case loopfmt.OpParam:
			if other, dup := names[l.name]; dup && l.name != "" {
				errs = append(errs, invalid(gn.ID, "param name %q is also used by node %s", l.name, other))
			}
			names[l.name] = gn.ID
			lo, hi := loopfmt.Unpack16(l.node.P[1])
			c.Params = append(c.Params, Param{Name: l.name, Node: gn.ID, Default: l.node.P[0], Min: int32(lo), Max: int32(hi)})
		case loopfmt.OpRemote:
			if l.src != nil {
				c.Remotes = append(c.Remotes, Remote{Index: len(c.Remotes), Node: gn.ID, Source: *l.src})
			}
		case loopfmt.OpEmitEvt, loopfmt.OpEmitTelem:
			if other, dup := emitted[l.name]; dup && l.name != "" {
				errs = append(errs, invalid(gn.ID, "name %q is also used by node %s", l.name, other))
			}
			emitted[l.name] = gn.ID
			emitNames[s] = l.name
			c.Emits = append(c.Emits, Emit{Node: gn.ID, Slot: s, Name: l.name, Telem: info.Code == loopfmt.OpEmitTelem})
		}
	}
	if len(errs) > 0 {
		return Compiled{}, errs
	}
	if err := loopfmt.Validate(nodes, prof); err != nil {
		var ves loopfmt.Errors
		if !errors.As(err, &ves) {
			return Compiled{}, err
		}
		// ponytail: Msg can name another node by slot ("(node 2)"); the
		// editor highlights by Node, which is mapped. Rewrite Msg if users trip on it.
		for _, e := range ves {
			id := ""
			if e.Node >= 0 {
				id = g.Nodes[seq[e.Node]].ID
			}
			errs = append(errs, Error{Node: id, Reason: e.Reason, Msg: e.Msg})
		}
		return Compiled{}, errs
	}
	src, id, err := loopfmt.Generate(loopfmt.Program{Nodes: nodes, Labels: labels, Prefixes: prefixes, Names: emitNames, Namespace: "iot::loop::gen"})
	if err != nil {
		return Compiled{}, fmt.Errorf("generate a validated loop: %w", err)
	}
	c.Nodes = nodes
	c.Source, c.SourceID = src, id
	c.Tune = loopfmt.Tunes(nodes)
	return c, nil
}
