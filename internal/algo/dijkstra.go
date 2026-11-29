package algo

import (
	"time"

	"github.com/ScyBerry297/routing-engine/internal/graph"
)

// Dijkstra is the textbook algorithm with a binary heap and early exit when
// the target is settled. It is the correctness oracle: every other router is
// differentially tested against it.
//
// Complexity: O((n + m) log n) worst case; for a point-to-point query it
// settles every node closer than the target.
type Dijkstra struct {
	g  *graph.Graph
	ws *Workspace
}

// NewDijkstra returns a Dijkstra router with its own workspace.
func NewDijkstra(g *graph.Graph) *Dijkstra {
	return &Dijkstra{g: g, ws: NewWorkspace(g.NumNodes())}
}

// Query implements Router.
func (d *Dijkstra) Query(src, dst uint32, opts Options) (Result, error) {
	start := time.Now()
	if err := checkRange(src, dst, d.g.NumNodes()); err != nil {
		return Result{}, err
	}
	if src == dst {
		return trivial(src, opts, start), nil
	}
	var res Result
	d.run(src, dst, -1, opts.RecordSettled, &res)
	if d.ws.Settled(dst) {
		res.Found = true
		res.Distance = d.ws.Dist(dst)
		res.Path = d.ws.PathTo(dst)
	}
	res.Stats.Duration = time.Since(start)
	return res, nil
}

// SettleOrder runs Dijkstra from src without a target and returns the first
// limit settled nodes in settle order (all reachable nodes if limit < 0).
// It is used to build Dijkstra-rank query sets.
func (d *Dijkstra) SettleOrder(src uint32, limit int) ([]uint32, error) {
	if err := checkRange(src, src, d.g.NumNodes()); err != nil {
		return nil, err
	}
	var res Result
	d.run(src, NoNode, limit, true, &res)
	return res.Settled, nil
}

// run is the core loop. It stops when dst is settled, when limit nodes are
// settled (limit >= 0), or when the queue is empty.
func (d *Dijkstra) run(src, dst uint32, limit int, record bool, res *Result) {
	g, ws := d.g, d.ws
	ws.Reset()
	ws.Set(src, 0, NoNode, NoNode)
	ws.Heap.Push(0, src)
	for ws.Heap.Len() > 0 {
		it := ws.Heap.Pop()
		u := it.Node
		if ws.Settled(u) {
			continue // stale entry
		}
		ws.MarkSettled(u)
		res.Stats.NodesSettled++
		if record {
			res.Settled = append(res.Settled, u)
		}
		if u == dst || (limit >= 0 && res.Stats.NodesSettled >= limit) {
			return
		}
		du := it.Key
		for i := g.Offsets[u]; i < g.Offsets[u+1]; i++ {
			v := g.Targets[i]
			res.Stats.EdgesRelaxed++
			nd := du + uint64(g.Weights[i])
			if nd < ws.Dist(v) {
				ws.Set(v, nd, u, i)
				ws.Heap.Push(nd, v)
			}
		}
	}
}
