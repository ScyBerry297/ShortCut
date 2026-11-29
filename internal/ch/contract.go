package ch

import (
	"fmt"
	"math"
	"time"

	"github.com/ScyBerry297/routing-engine/internal/algo"
	"github.com/ScyBerry297/routing-engine/internal/graph"
)

// Params control preprocessing. The zero value is not useful; start from
// DefaultParams.
type Params struct {
	// WitnessSettleLimit caps the nodes settled by one witness search
	// (<= 0 means unlimited). A capped search may miss a witness, which only
	// adds an unnecessary shortcut; the answer stays exact because a
	// shortcut always has the length of a real path.
	WitnessSettleLimit int

	// Priority = EdgeDiff*edgeDifference + ContractedNeighbors*cn + Level*level,
	// where edgeDifference = shortcutsAdded - (inDegree + outDegree),
	// cn = neighbours already contracted, level = 1 + max level of contracted
	// neighbours (the depth of the hierarchy below the node).
	//
	// Edge difference keeps the graph sparse. Contracted neighbours spreads
	// contraction uniformly across the map instead of eating one region at a
	// time, which keeps the hierarchy shallow. Level bounds the depth of
	// the search space directly.
	EdgeDiff, ContractedNeighbors, Level int64

	// RecomputeNeighbors re-simulates the priority of every neighbour after
	// contracting a node (more accurate ordering, slower preprocessing). If
	// false, neighbours only get their cn/level terms updated lazily.
	RecomputeNeighbors bool
}

// DefaultParams returns the parameters used unless overridden. They were
// chosen from the experiments recorded in the README: on a 1M-node graph,
// 2*ED + CN + level gave the fewest shortcuts, the smallest query search
// spaces and faster preprocessing than the other variants tried, and a
// witness limit above 500 changed nothing while 50 added shortcuts.
func DefaultParams() Params {
	return Params{
		WitnessSettleLimit:  500,
		EdgeDiff:            2,
		ContractedNeighbors: 1,
		Level:               1,
		RecomputeNeighbors:  true,
	}
}

// BuildStats reports what preprocessing did.
type BuildStats struct {
	Duration           time.Duration
	Shortcuts          int // shortcut edges in the final hierarchy
	OriginalEdges      int
	WitnessSearches    int // real (non-simulated) witness searches
	WitnessLimitHits   int // of those, how many stopped at the settle limit
	PriorityRecomputes int
}

// arc is an edge in the dynamic working graph. node is the target for out
// arcs and the source for in arcs.
type arc struct {
	node, weight, middle uint32
}

type contractor struct {
	p          Params
	out, in    [][]arc
	contracted []bool
	cn, level  []int64
	prio       []int64
	ws         *algo.Workspace // witness search
	mark       []uint32        // neighbour de-duplication stamps
	markCur    uint32
	stats      BuildStats
	// Counters for the most recent call to shortcuts().
	lastSearches, lastHits int

	upArcs, downArcs [][]arc
}

// Build contracts every node of g and returns the hierarchy. It is
// deterministic: the same graph and parameters give identical arrays
// (ties in the priority queue are broken by node ID, and no map iteration
// is involved).
//
// Complexity: no useful worst-case bound is known for heuristic orderings
// (finding an optimal order is NP-hard); each contraction runs one bounded
// Dijkstra per in-neighbour, so the observed cost depends on node degrees
// and on how many shortcuts the ordering creates.
func Build(g *graph.Graph, p Params) (*Hierarchy, BuildStats, error) {
	return build(g, p, nil)
}

// build is Build with an optional forced contraction order (used by tests
// to check exact shortcut sets on hand-built graphs).
func build(g *graph.Graph, p Params, order []uint32) (*Hierarchy, BuildStats, error) {
	start := time.Now()
	n := g.NumNodes()
	c := &contractor{
		p:          p,
		out:        make([][]arc, n),
		in:         make([][]arc, n),
		contracted: make([]bool, n),
		cn:         make([]int64, n),
		level:      make([]int64, n),
		prio:       make([]int64, n),
		ws:         algo.NewWorkspace(n),
		mark:       make([]uint32, n),
		upArcs:     make([][]arc, n),
		downArcs:   make([][]arc, n),
	}
	c.stats.OriginalEdges = g.NumEdges()
	for u := 0; u < n; u++ {
		for i := g.Offsets[u]; i < g.Offsets[u+1]; i++ {
			if v := g.Targets[i]; v != uint32(u) { // self loops never help
				c.addArc(uint32(u), v, g.Weights[i], NoMiddle)
			}
		}
	}

	rank := make([]uint32, n)
	if order != nil {
		if len(order) != n {
			return nil, c.stats, fmt.Errorf("ch: forced order has %d nodes, want %d", len(order), n)
		}
		for i, v := range order {
			if err := c.contract(v); err != nil {
				return nil, c.stats, err
			}
			rank[v] = uint32(i)
		}
		h := c.hierarchy(rank, uint32(g.NumEdges()))
		c.stats.Shortcuts = h.NumShortcuts()
		c.stats.Duration = time.Since(start)
		return h, c.stats, nil
	}

	// Initial priorities by simulated contraction.
	var pq algo.Heap
	for v := 0; v < n; v++ {
		pr, err := c.priority(uint32(v))
		if err != nil {
			return nil, c.stats, err
		}
		c.prio[v] = pr
		pq.Push(encode(pr), uint32(v))
	}

	next := uint32(0)
	stale := func(it algo.Item) bool {
		return c.contracted[it.Node] || it.Key != encode(c.prio[it.Node])
	}
	for pq.Len() > 0 {
		it := pq.Pop()
		if stale(it) {
			continue
		}
		v := it.Node
		// Lazy update: the stored priority may be outdated because the
		// node's neighbourhood changed. Recompute; if the node is no longer
		// the minimum, put it back.
		pr, err := c.priority(v)
		if err != nil {
			return nil, c.stats, err
		}
		c.prio[v] = pr
		for pq.Len() > 0 && stale(pq.Min()) {
			pq.Pop()
		}
		if pq.Len() > 0 {
			top := pq.Min()
			if encode(pr) > top.Key || (encode(pr) == top.Key && v > top.Node) {
				pq.Push(encode(pr), v)
				continue
			}
		}
		if err := c.contract(v); err != nil {
			return nil, c.stats, err
		}
		rank[v] = next
		next++
		if err := c.updateNeighbors(v, &pq); err != nil {
			return nil, c.stats, err
		}
	}

	h := c.hierarchy(rank, uint32(g.NumEdges()))
	c.stats.Shortcuts = h.NumShortcuts()
	c.stats.Duration = time.Since(start)
	return h, c.stats, nil
}

// encode maps an int64 priority to a uint64 heap key preserving order.
func encode(p int64) uint64 { return uint64(p) ^ (1 << 63) }

// addArc inserts u->w into the working graph, keeping only the cheaper of
// two parallel arcs.
func (c *contractor) addArc(u, w, weight, middle uint32) {
	for i := range c.out[u] {
		if c.out[u][i].node == w {
			if weight < c.out[u][i].weight {
				c.out[u][i].weight, c.out[u][i].middle = weight, middle
				for j := range c.in[w] {
					if c.in[w][j].node == u {
						c.in[w][j].weight, c.in[w][j].middle = weight, middle
						break
					}
				}
			}
			return
		}
	}
	c.out[u] = append(c.out[u], arc{w, weight, middle})
	c.in[w] = append(c.in[w], arc{u, weight, middle})
}

// removeArc deletes the arc pointing at node x from list (order of the
// remaining arcs is preserved, so behaviour stays deterministic).
func removeArc(list []arc, x uint32) []arc {
	for i := range list {
		if list[i].node == x {
			return append(list[:i], list[i+1:]...)
		}
	}
	return list
}

// shortcuts finds the shortcuts needed to contract v and calls emit for each.
// It runs one witness search per in-neighbour u, covering all out-neighbours
// w at once. The search ignores v and stops when the queue minimum exceeds
// the longest u->v->w candidate or when the settle limit is reached.
func (c *contractor) shortcuts(v uint32, emit func(u, w uint32, weight uint64)) {
	ws := c.ws
	c.lastSearches, c.lastHits = 0, 0
	for _, ia := range c.in[v] {
		u := ia.node
		maxNeed := uint64(0)
		for _, oa := range c.out[v] {
			if oa.node != u {
				maxNeed = max(maxNeed, uint64(ia.weight)+uint64(oa.weight))
			}
		}
		if maxNeed == 0 {
			continue // v's only out-neighbour is u itself
		}
		c.lastSearches++
		if c.witnessSearch(u, v, maxNeed) {
			c.lastHits++
		}
		for _, oa := range c.out[v] {
			w := oa.node
			if w == u {
				continue
			}
			need := uint64(ia.weight) + uint64(oa.weight)
			// Tentative distances are lengths of real paths that avoid v, so
			// any label <= need is a valid witness even if not settled.
			if ws.Dist(w) > need {
				emit(u, w, need)
			}
		}
	}
}

// witnessSearch runs the bounded Dijkstra from src avoiding skip. It reports
// whether the settle limit cut the search short.
func (c *contractor) witnessSearch(src, skip uint32, maxDist uint64) (limitHit bool) {
	ws := c.ws
	ws.Reset()
	ws.Set(src, 0, algo.NoNode, algo.NoNode)
	ws.Heap.Push(0, src)
	settled := 0
	for ws.Heap.Len() > 0 {
		it := ws.Heap.Pop()
		x := it.Node
		if ws.Settled(x) {
			continue
		}
		if it.Key > maxDist {
			return false
		}
		if c.p.WitnessSettleLimit > 0 && settled >= c.p.WitnessSettleLimit {
			return true
		}
		ws.MarkSettled(x)
		settled++
		for _, a := range c.out[x] {
			if a.node == skip {
				continue
			}
			nd := it.Key + uint64(a.weight)
			if nd < ws.Dist(a.node) {
				ws.Set(a.node, nd, x, algo.NoNode)
				ws.Heap.Push(nd, a.node)
			}
		}
	}
	return false
}

// priority simulates contracting v and returns its priority.
func (c *contractor) priority(v uint32) (int64, error) {
	c.stats.PriorityRecomputes++
	added := int64(0)
	c.shortcuts(v, func(u, w uint32, weight uint64) { added++ })
	ed := added - int64(len(c.in[v])+len(c.out[v]))
	return c.p.EdgeDiff*ed + c.p.ContractedNeighbors*c.cn[v] + c.p.Level*c.level[v], nil
}

// contract removes v from the working graph, records its remaining arcs
// (all to uncontracted, hence higher-ranked, nodes) as its up and down
// edges, and inserts the needed shortcuts.
func (c *contractor) contract(v uint32) error {
	type sc struct {
		u, w   uint32
		weight uint64
	}
	var add []sc
	c.shortcuts(v, func(u, w uint32, weight uint64) {
		add = append(add, sc{u, w, weight})
	})
	c.stats.WitnessSearches += c.lastSearches
	c.stats.WitnessLimitHits += c.lastHits

	c.upArcs[v] = append([]arc(nil), c.out[v]...)
	c.downArcs[v] = append([]arc(nil), c.in[v]...)
	c.contracted[v] = true
	for _, a := range c.in[v] {
		c.out[a.node] = removeArc(c.out[a.node], v)
	}
	for _, a := range c.out[v] {
		c.in[a.node] = removeArc(c.in[a.node], v)
	}
	c.out[v], c.in[v] = nil, nil

	for _, s := range add {
		if s.weight > math.MaxUint32 {
			return fmt.Errorf("ch: shortcut %d->%d weight %d overflows uint32 milliseconds", s.u, s.w, s.weight)
		}
		c.addArc(s.u, s.w, uint32(s.weight), v)
	}
	return nil
}

// updateNeighbors bumps the contracted-neighbour count and level of v's
// former neighbours and, if configured, recomputes their priorities.
func (c *contractor) updateNeighbors(v uint32, pq *algo.Heap) error {
	c.markCur++
	visit := func(x uint32) error {
		if c.mark[x] == c.markCur {
			return nil
		}
		c.mark[x] = c.markCur
		c.cn[x]++
		c.level[x] = max(c.level[x], c.level[v]+1)
		if c.p.RecomputeNeighbors {
			pr, err := c.priority(x)
			if err != nil {
				return err
			}
			c.prio[x] = pr
		} else {
			c.prio[x] += c.p.ContractedNeighbors // cn grew by one; level is refreshed on pop
		}
		pq.Push(encode(c.prio[x]), x)
		return nil
	}
	for _, a := range c.upArcs[v] {
		if err := visit(a.node); err != nil {
			return err
		}
	}
	for _, a := range c.downArcs[v] {
		if err := visit(a.node); err != nil {
			return err
		}
	}
	return nil
}

// hierarchy packs the recorded arcs into the up and down CSR arrays.
func (c *contractor) hierarchy(rank []uint32, origEdges uint32) *Hierarchy {
	n := len(rank)
	h := &Hierarchy{
		NumOriginalEdges: origEdges,
		Rank:             rank,
		UpOffsets:        make([]uint32, n+1),
		DownOffsets:      make([]uint32, n+1),
	}
	for v := 0; v < n; v++ {
		for _, a := range c.upArcs[v] {
			h.UpTargets = append(h.UpTargets, a.node)
			h.UpWeights = append(h.UpWeights, a.weight)
			h.UpMiddles = append(h.UpMiddles, a.middle)
		}
		h.UpOffsets[v+1] = uint32(len(h.UpTargets))
		for _, a := range c.downArcs[v] {
			h.DownSources = append(h.DownSources, a.node)
			h.DownWeights = append(h.DownWeights, a.weight)
			h.DownMiddles = append(h.DownMiddles, a.middle)
		}
		h.DownOffsets[v+1] = uint32(len(h.DownSources))
	}
	// Keep slices non-nil so empty graphs serialise and compare cleanly.
	for _, s := range []*[]uint32{&h.UpTargets, &h.UpWeights, &h.UpMiddles, &h.DownSources, &h.DownWeights, &h.DownMiddles} {
		if *s == nil {
			*s = []uint32{}
		}
	}
	return h
}
