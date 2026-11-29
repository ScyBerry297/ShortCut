package ch

import (
	"fmt"
	"time"

	"github.com/ScyBerry297/routing-engine/internal/algo"
)

// Router answers queries on a Hierarchy. It owns two workspaces and is not
// safe for concurrent use; create one per goroutine (the Hierarchy itself is
// shared).
type Router struct {
	h      *Hierarchy
	fw, bw *algo.Workspace
	stall  bool
	// lastMeet is the node where the most recent query's two searches met
	// (algo.NoNode if there was none). Trace reads it.
	lastMeet uint32
}

// NewRouter returns a CH query router. If stallOnDemand is true the query
// uses stall-on-demand (see Query).
func NewRouter(h *Hierarchy, stallOnDemand bool) *Router {
	return &Router{h: h, fw: algo.NewWorkspace(h.NumNodes()), bw: algo.NewWorkspace(h.NumNodes()), stall: stallOnDemand, lastMeet: algo.NoNode}
}

// Query implements algo.Router.
//
// The forward search relaxes only up edges from src; the backward search
// relaxes only down entries from dst (upward in the reverse graph). The two
// alternate. mu is updated whenever a node labelled by one side gets a
// (better) label from the other. Unlike plain bidirectional Dijkstra, the
// topF + topB >= mu test is not valid here (each search only sees an upward
// subgraph), so each direction runs until its own queue minimum is >= mu or
// its queue is empty; both must stop. Stopping at the first meeting would be
// wrong.
//
// Stall-on-demand: when the forward search settles u at distance d, it
// checks u's down entries x->u. If x is labelled with dF(x) + w(x,u) < d,
// then u's label cannot lie on a shortest up-down path (there is a shorter
// way to reach u through a higher node), so u's edges are not relaxed.
// The backward search does the same with up edges. Stalled nodes still count
// as settled; the edges examined by stall checks are not counted in
// EdgesRelaxed (they are not relaxed), but their cost shows in query time.
func (r *Router) Query(src, dst uint32, opts algo.Options) (algo.Result, error) {
	start := time.Now()
	h := r.h
	n := h.NumNodes()
	r.lastMeet = algo.NoNode
	if int(src) >= n || int(dst) >= n {
		return algo.Result{}, fmt.Errorf("%w: src=%d dst=%d, graph has %d nodes", algo.ErrNodeOutOfRange, src, dst, n)
	}
	var res algo.Result
	if src == dst {
		res = algo.Result{Found: true, Path: []uint32{src}}
		if opts.RecordSettled {
			res.Settled = []uint32{src}
		}
		res.Stats.Duration = time.Since(start)
		return res, nil
	}

	fw, bw := r.fw, r.bw
	fw.Reset()
	bw.Reset()
	fw.Set(src, 0, algo.NoNode, algo.NoNode)
	fw.Heap.Push(0, src)
	bw.Set(dst, 0, algo.NoNode, algo.NoNode)
	bw.Heap.Push(0, dst)
	mu, meet := algo.Infinity, algo.NoNode
	activeF, activeB := true, true
	forward := true

	for activeF || activeB {
		if forward && !activeF {
			forward = false
		} else if !forward && !activeB {
			forward = true
		}
		ws, other := fw, bw
		offsets, nbrs, weights := h.UpOffsets, h.UpTargets, h.UpWeights
		stallOff, stallNbrs, stallW := h.DownOffsets, h.DownSources, h.DownWeights
		settled := &res.Settled
		if !forward {
			ws, other = bw, fw
			offsets, nbrs, weights = h.DownOffsets, h.DownSources, h.DownWeights
			stallOff, stallNbrs, stallW = h.UpOffsets, h.UpTargets, h.UpWeights
			settled = &res.SettledBackward
		}
		dir := forward
		forward = !forward

		if ws.Heap.Len() == 0 || ws.Heap.Min().Key >= mu {
			if dir {
				activeF = false
			} else {
				activeB = false
			}
			continue
		}
		it := ws.Heap.Pop()
		u := it.Node
		if ws.Settled(u) {
			continue
		}
		ws.MarkSettled(u)
		res.Stats.NodesSettled++
		if opts.RecordSettled {
			*settled = append(*settled, u)
		}
		du := it.Key

		if r.stall {
			stalled := false
			for i := stallOff[u]; i < stallOff[u+1]; i++ {
				x := stallNbrs[i]
				if ws.Labelled(x) && ws.Dist(x)+uint64(stallW[i]) < du {
					stalled = true
					break
				}
			}
			if stalled {
				continue
			}
		}

		for i := offsets[u]; i < offsets[u+1]; i++ {
			v := nbrs[i]
			res.Stats.EdgesRelaxed++
			nd := du + uint64(weights[i])
			if nd < ws.Dist(v) {
				ws.Set(v, nd, u, i)
				ws.Heap.Push(nd, v)
				if other.Labelled(v) {
					if c := nd + other.Dist(v); c < mu {
						mu, meet = c, v
					}
				}
			}
		}
	}

	r.lastMeet = meet
	if meet != algo.NoNode {
		path, err := r.unpackPath(meet)
		if err != nil {
			return algo.Result{}, err
		}
		res.Found = true
		res.Distance = mu
		res.Path = path
	}
	res.Stats.Duration = time.Since(start)
	return res, nil
}

// unpackPath turns the meeting point of the two searches into a path of
// original-graph nodes: it collects the hierarchy edges src..meet (forward
// parent chain) and meet..dst (backward parent chain) and unpacks each.
func (r *Router) unpackPath(meet uint32) ([]uint32, error) {
	h := r.h
	var up []edge // forward chain, collected backwards
	for x := meet; ; {
		p, e := r.fw.Parent(x)
		if p == algo.NoNode {
			break
		}
		up = append(up, edge{p, x, h.UpWeights[e], h.UpMiddles[e]})
		x = p
	}
	src := meet
	if len(up) > 0 {
		src = up[len(up)-1].from
	}
	path := []uint32{src}
	var err error
	for i := len(up) - 1; i >= 0; i-- {
		if path, err = h.unpack(up[i], path); err != nil {
			return nil, err
		}
	}
	for x := meet; ; {
		p, e := r.bw.Parent(x)
		if p == algo.NoNode {
			break
		}
		// Backward parent p was reached from x via down entry e at p, which
		// stores the edge x->p.
		if path, err = h.unpack(edge{x, p, h.DownWeights[e], h.DownMiddles[e]}, path); err != nil {
			return nil, err
		}
		x = p
	}
	return path, nil
}
