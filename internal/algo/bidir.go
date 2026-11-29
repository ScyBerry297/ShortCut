package algo

import (
	"time"

	"github.com/ScyBerry297/routing-engine/internal/graph"
)

// Bidirectional runs Dijkstra forward from the source on G and backward from
// the target on the transpose graph, strictly alternating one settle step at
// a time.
//
// mu is the length of the best s-t path seen so far. Whenever either search
// labels a node that the other search has also labelled, the concatenation
// is a real s-t path, so mu = min(mu, dF(v) + dB(v)). The search stops when
// topF + topB >= mu: every s-t path not yet examined must pass through a node
// unsettled in both directions and is therefore at least topF + topB long.
// Stopping at the first meeting instead is a classic bug, because the first
// node settled by both sides need not lie on a shortest path.
type Bidirectional struct {
	g, rev *graph.Graph
	fw, bw *Workspace
}

// NewBidirectional returns a router. rev must be g.Reverse(); it is passed in
// so many routers can share one transpose.
func NewBidirectional(g, rev *graph.Graph) *Bidirectional {
	return &Bidirectional{g: g, rev: rev, fw: NewWorkspace(g.NumNodes()), bw: NewWorkspace(g.NumNodes())}
}

// Query implements Router.
func (b *Bidirectional) Query(src, dst uint32, opts Options) (Result, error) {
	start := time.Now()
	if err := checkRange(src, dst, b.g.NumNodes()); err != nil {
		return Result{}, err
	}
	if src == dst {
		return trivial(src, opts, start), nil
	}
	var res Result
	fw, bw := b.fw, b.bw
	fw.Reset()
	bw.Reset()
	fw.Set(src, 0, NoNode, NoNode)
	fw.Heap.Push(0, src)
	bw.Set(dst, 0, NoNode, NoNode)
	bw.Heap.Push(0, dst)
	mu, meet := Infinity, NoNode

	forward := true
	for fw.Heap.Len() > 0 && bw.Heap.Len() > 0 {
		// Heap minima may be stale entries; a stale key is still a valid
		// lower bound, so the stop test stays correct (just conservative).
		if mu != Infinity && fw.Heap.Min().Key+bw.Heap.Min().Key >= mu {
			break
		}
		g, ws, other, settled := b.g, fw, bw, &res.Settled
		if !forward {
			g, ws, other, settled = b.rev, bw, fw, &res.SettledBackward
		}
		forward = !forward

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
		for i := g.Offsets[u]; i < g.Offsets[u+1]; i++ {
			v := g.Targets[i]
			res.Stats.EdgesRelaxed++
			nd := du + uint64(g.Weights[i])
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

	if meet != NoNode {
		res.Found = true
		res.Distance = mu
		res.Path = joinPaths(fw.PathTo(meet), bw, meet)
	}
	res.Stats.Duration = time.Since(start)
	return res, nil
}

// joinPaths appends the backward search's parent chain from meet to the
// target onto the forward path src..meet.
func joinPaths(fwdPath []uint32, bw *Workspace, meet uint32) []uint32 {
	path := fwdPath
	for x, _ := bw.Parent(meet); x != NoNode; x, _ = bw.Parent(x) {
		path = append(path, x)
	}
	return path
}
