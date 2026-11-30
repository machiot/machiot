package loops

import "slices"

const cycleMsg = "is in a feedback loop; hold state with SR, CTU or HYST instead"

// order returns graph indices in slot order, so that every wire runs from an
// earlier slot to a later one (Kahn's algorithm, ties in graph order). On a
// cycle it returns an error for each node left on one.
func order(g Graph, srcs [][3]int) ([]int, Errors) {
	n := len(srcs)
	placed := make([]bool, n)
	ready := func(i int) bool {
		for _, s := range srcs[i] {
			if s >= 0 && !placed[s] {
				return false
			}
		}
		return true
	}
	seq := make([]int, 0, n)
	for len(seq) < n {
		next := -1
		for i := 0; i < n && next < 0; i++ {
			if !placed[i] && ready(i) {
				next = i
			}
		}
		if next < 0 {
			break
		}
		placed[next] = true
		seq = append(seq, next)
	}
	if len(seq) == n {
		return seq, nil
	}
	// ponytail: trims nodes that only lead away from a cycle; a node between
	// two cycles is still reported. Use SCCs if that ever confuses anyone.
	left := make([]bool, n)
	for i := range left {
		left[i] = !placed[i]
	}
	for changed := true; changed; {
		changed = false
		for i := range n {
			if !left[i] {
				continue
			}
			feeds := false
			for j := 0; j < n && !feeds; j++ {
				feeds = left[j] && slices.Contains(srcs[j][:], i)
			}
			if !feeds {
				left[i], changed = false, true
			}
		}
	}
	var errs Errors
	for i := range n {
		if left[i] {
			errs = append(errs, invalid(g.Nodes[i].ID, cycleMsg))
		}
	}
	return nil, errs
}
