// Package ch implements Contraction Hierarchies (Geisberger, Sanders,
// Schultes, Delling 2008): a preprocessing step that orders nodes by
// importance and adds shortcut edges, and a query that runs a bidirectional
// Dijkstra which only ever moves "upward" in that order.
//
// Correctness argument in one paragraph: contracting node v removes it from
// the working graph, but for every pair u->v->w whose shortest connection
// needs v, a shortcut u->w of the same length is added. Distances among the
// remaining nodes are therefore preserved at every step. Consequently every
// shortest s-t path has an equally long representation in the final edge set
// that first climbs to higher ranks and then descends ("up-down path"): take
// the highest-ranked node on the path; every lower stretch between
// higher-ranked nodes has been bridged by shortcuts. The forward search from
// s explores all upward paths, the backward search from t explores all
// upward paths in the reverse graph, and they meet at the top of that
// up-down path, so the minimum over meeting nodes is the exact distance.
//
// Files:
//   - contract.go: node ordering and contraction (preprocessing).
//   - query.go:    the upward bidirectional query, stall-on-demand, unpacking.
//   - serialize.go: the .ch file format.
package ch

import (
	"fmt"
	"math"
)

// NoMiddle marks an original (non-shortcut) edge.
const NoMiddle = math.MaxUint32

// Hierarchy is the query structure produced by preprocessing. It is
// immutable after construction and safe to share between goroutines.
//
// Up CSR: for node u, entries [UpOffsets[u], UpOffsets[u+1]) are edges
// u->UpTargets[i] with Rank[target] > Rank[u].
//
// Down CSR: for node y, entries [DownOffsets[y], DownOffsets[y+1]) are edges
// DownSources[i]->y with Rank[source] > Rank[y]. The backward search walks
// them from y to the source, i.e. upward in the reverse graph.
//
// Middles hold the contracted node a shortcut bypasses, or NoMiddle.
type Hierarchy struct {
	NumOriginalEdges uint32 // edge count of the graph it was built from
	Rank             []uint32

	UpOffsets, UpTargets, UpWeights, UpMiddles         []uint32
	DownOffsets, DownSources, DownWeights, DownMiddles []uint32
}

// NumNodes returns the number of nodes.
func (h *Hierarchy) NumNodes() int { return len(h.Rank) }

// NumEdges returns the number of up plus down edges (original and shortcut).
func (h *Hierarchy) NumEdges() int { return len(h.UpTargets) + len(h.DownSources) }

// NumShortcuts counts edges that are shortcuts.
func (h *Hierarchy) NumShortcuts() int {
	n := 0
	for _, m := range h.UpMiddles {
		if m != NoMiddle {
			n++
		}
	}
	for _, m := range h.DownMiddles {
		if m != NoMiddle {
			n++
		}
	}
	return n
}

// SizeBytes returns the memory used by the hierarchy's arrays.
func (h *Hierarchy) SizeBytes() int64 {
	words := len(h.Rank) + len(h.UpOffsets) + len(h.DownOffsets) +
		4*len(h.UpTargets) + 4*len(h.DownSources)
	return int64(words) * 4
}

// findUp returns the index of the cheapest up edge a->b, or -1.
func (h *Hierarchy) findUp(a, b uint32) int {
	best := -1
	for i := h.UpOffsets[a]; i < h.UpOffsets[a+1]; i++ {
		if h.UpTargets[i] == b && (best < 0 || h.UpWeights[i] < h.UpWeights[best]) {
			best = int(i)
		}
	}
	return best
}

// findDown returns the index of the cheapest down entry for edge a->b
// (stored at b), or -1.
func (h *Hierarchy) findDown(a, b uint32) int {
	best := -1
	for i := h.DownOffsets[b]; i < h.DownOffsets[b+1]; i++ {
		if h.DownSources[i] == a && (best < 0 || h.DownWeights[i] < h.DownWeights[best]) {
			best = int(i)
		}
	}
	return best
}

// edge is one hierarchy edge, used during unpacking.
type edge struct {
	from, to, weight, middle uint32
}

// children returns the two halves of shortcut e = (a -> b via m).
// Because m was contracted before both a and b, a->m is stored as a down
// entry at m (rank a > rank m) and m->b as an up edge at m (rank b > rank m).
func (h *Hierarchy) children(e edge) (first, second edge, err error) {
	m := e.middle
	i := h.findDown(e.from, m)
	j := h.findUp(m, e.to)
	if i < 0 || j < 0 {
		return edge{}, edge{}, fmt.Errorf("ch: shortcut %d->%d via %d has a missing child edge", e.from, e.to, m)
	}
	first = edge{e.from, m, h.DownWeights[i], h.DownMiddles[i]}
	second = edge{m, e.to, h.UpWeights[j], h.UpMiddles[j]}
	return first, second, nil
}

// unpack appends the original-graph nodes of e (excluding e.from) to path.
// It uses an explicit stack, so deeply nested shortcuts cannot overflow the
// goroutine stack.
func (h *Hierarchy) unpack(e edge, path []uint32) ([]uint32, error) {
	stack := []edge{e}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if x.middle == NoMiddle {
			path = append(path, x.to)
			continue
		}
		a, b, err := h.children(x)
		if err != nil {
			return path, err
		}
		stack = append(stack, b, a) // a is processed first
	}
	return path, nil
}

// Verify checks the hierarchy's semantic invariants: ranks form a
// permutation, up edges go to higher rank, down entries come from higher
// rank, and every shortcut's weight equals the sum of its two child edges
// (which therefore recursively bottom out in original edges).
func (h *Hierarchy) Verify() error {
	n := h.NumNodes()
	seen := make([]bool, n)
	for v, r := range h.Rank {
		if int(r) >= n || seen[r] {
			return fmt.Errorf("ch: rank array is not a permutation (node %d rank %d)", v, r)
		}
		seen[r] = true
	}
	for u := 0; u < n; u++ {
		for i := h.UpOffsets[u]; i < h.UpOffsets[u+1]; i++ {
			e := edge{uint32(u), h.UpTargets[i], h.UpWeights[i], h.UpMiddles[i]}
			if h.Rank[e.to] <= h.Rank[e.from] {
				return fmt.Errorf("ch: up edge %d->%d does not go up in rank", e.from, e.to)
			}
			if err := h.verifyShortcut(e); err != nil {
				return err
			}
		}
		for i := h.DownOffsets[u]; i < h.DownOffsets[u+1]; i++ {
			e := edge{h.DownSources[i], uint32(u), h.DownWeights[i], h.DownMiddles[i]}
			if h.Rank[e.from] <= h.Rank[e.to] {
				return fmt.Errorf("ch: down entry %d->%d does not come from higher rank", e.from, e.to)
			}
			if err := h.verifyShortcut(e); err != nil {
				return err
			}
		}
	}
	return nil
}

func (h *Hierarchy) verifyShortcut(e edge) error {
	if e.middle == NoMiddle {
		return nil
	}
	if r := h.Rank[e.middle]; r >= h.Rank[e.from] || r >= h.Rank[e.to] {
		return fmt.Errorf("ch: shortcut %d->%d bypasses %d, which is not lower in rank", e.from, e.to, e.middle)
	}
	a, b, err := h.children(e)
	if err != nil {
		return err
	}
	if uint64(a.weight)+uint64(b.weight) != uint64(e.weight) {
		return fmt.Errorf("ch: shortcut %d->%d weight %d != %d + %d", e.from, e.to, e.weight, a.weight, b.weight)
	}
	return nil
}
