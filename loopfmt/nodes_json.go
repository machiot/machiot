package loopfmt

import (
	"encoding/json"
	"errors"
	"fmt"
)

// JSONNode is one node as spec/loop/*.json and machiotsim --loop files write it: op by name, p entries a
// number or a [lo, hi] pair packed with Pack16.
type JSONNode struct {
	Op    string            `json:"op"`
	Flags uint8             `json:"flags"`
	In    []uint8           `json:"in"`
	P     []json.RawMessage `json:"p"`
}

// ParseNodes reads the "nodes" array of a JSON object; other keys are ignored.
func ParseNodes(raw []byte) ([]Node, error) {
	var f struct {
		Nodes []JSONNode `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("loopfmt: nodes: %w", err)
	}
	if len(f.Nodes) == 0 {
		return nil, errors.New("loopfmt: nodes: none")
	}
	return buildJSONNodes(f.Nodes)
}

func buildJSONNodes(vn []JSONNode) ([]Node, error) {
	nodes := make([]Node, len(vn))
	for i, x := range vn {
		op, ok := OpByName(x.Op)
		if !ok || len(x.In) > 3 || len(x.P) > 2 {
			return nil, fmt.Errorf("loopfmt: node %d: bad op %q, %d inputs or %d params", i, x.Op, len(x.In), len(x.P))
		}
		nodes[i] = Node{Op: op, Flags: x.Flags, In: [3]uint8{Unused, Unused, Unused}}
		copy(nodes[i].In[:], x.In)
		for k, raw := range x.P {
			v, err := jsonParam(raw)
			if err != nil {
				return nil, fmt.Errorf("loopfmt: node %d: %w", i, err)
			}
			nodes[i].P[k] = v
		}
	}
	return nodes, nil
}

func jsonParam(raw json.RawMessage) (int32, error) {
	var v int32
	if json.Unmarshal(raw, &v) == nil {
		return v, nil
	}
	var pair [2]int16
	if err := json.Unmarshal(raw, &pair); err != nil {
		return 0, fmt.Errorf("p entry %s is neither a number nor a [lo, hi] pair", raw)
	}
	return Pack16(pair[0], pair[1]), nil
}
