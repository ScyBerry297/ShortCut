package algo

import (
	"math"
	"time"

	"github.com/ScyBerry297/routing-engine/internal/geo"
	"github.com/ScyBerry297/routing-engine/internal/graph"
)

// MaxSpeed returns the largest straight-line speed found on any edge, in
// meters per millisecond: max over edges (u,v) of haversine(u,v) / w(u,v).
//
// Using the empirical maximum (instead of a nominal "fastest road" speed)
// is what makes the A* heuristic provably admissible on this graph: weights
// were rounded to whole milliseconds and maxspeed tags can exceed defaults,
// so no constant chosen in advance is guaranteed to be an upper bound.
// The result is inflated by a relative 1e-9 so that floating-point rounding
// in the haversine triangle inequality cannot make h overestimate.
func MaxSpeed(g *graph.Graph) float64 {
	vmax := 0.0
	for u := 0; u < g.NumNodes(); u++ {
		for i := g.Offsets[u]; i < g.Offsets[u+1]; i++ {
			v := g.Targets[i]
			d := geo.HaversineMeters(g.Lat[u], g.Lon[u], g.Lat[v], g.Lon[v])
			if s := d / float64(g.Weights[i]); s > vmax {
				vmax = s
			}
		}
	}
	return vmax * (1 + 1e-9)
}

// Heuristic is the per-graph data A* needs, computed once and shared
// read-only by every AStar router: the speed bound vmax and each node's
// position as a point on the unit sphere (x, y, z).
//
// The heuristic is the straight-line chord distance through the Earth:
//
//	h(v) = floor(R * |p(v) - p(target)| / vmax)   [milliseconds]
//
// Why the chord instead of haversine: profiling showed 71% of A* time went
// to haversine's sin/cos/asin; the chord needs three subtractions, three
// multiplications and one sqrt. It stays exact because (1) the chord is
// never longer than the great-circle arc, which is never longer than
// vmax * w along any edge, so h never overestimates; and (2) chord length is
// a Euclidean distance, so it obeys the triangle inequality, which makes h
// consistent: h(u) <= w(u,v) + h(v) for every edge (flooring keeps this,
// since w is an integer). With a consistent heuristic a node's distance is
// final when it is popped, so A* with early exit returns exact distances.
// At city scale the chord is shorter than the arc by a relative ~d^2/(24R^2),
// i.e. the heuristic loses essentially nothing.
type Heuristic struct {
	x, y, z []float64
	vmax    float64 // meters per millisecond, from MaxSpeed
}

// NewHeuristic precomputes A*'s per-node data for g.
func NewHeuristic(g *graph.Graph) *Heuristic {
	n := g.NumNodes()
	h := &Heuristic{x: make([]float64, n), y: make([]float64, n), z: make([]float64, n), vmax: MaxSpeed(g)}
	const rad = math.Pi / 180
	for v := 0; v < n; v++ {
		la, lo := g.Lat[v]*rad, g.Lon[v]*rad
		h.x[v] = math.Cos(la) * math.Cos(lo)
		h.y[v] = math.Cos(la) * math.Sin(lo)
		h.z[v] = math.Sin(la)
	}
	return h
}

// estimate returns h(v) for target t in milliseconds.
func (h *Heuristic) estimate(v, t uint32) uint64 {
	if h.vmax <= 0 {
		return 0
	}
	dx, dy, dz := h.x[v]-h.x[t], h.y[v]-h.y[t], h.z[v]-h.z[t]
	return uint64(math.Floor(geo.EarthRadiusMeters * math.Sqrt(dx*dx+dy*dy+dz*dz) / h.vmax))
}

// AStar is goal-directed Dijkstra: nodes are popped in order of
// g(v) + h(v), where h is the consistent lower bound described at Heuristic.
type AStar struct {
	g  *graph.Graph
	ws *Workspace
	h  *Heuristic
}

// NewAStar returns an A* router. h must come from NewHeuristic(g) and can
// be shared by all routers.
func NewAStar(g *graph.Graph, h *Heuristic) *AStar {
	return &AStar{g: g, ws: NewWorkspace(g.NumNodes()), h: h}
}

// Query implements Router.
func (a *AStar) Query(src, dst uint32, opts Options) (Result, error) {
	start := time.Now()
	g, ws := a.g, a.ws
	if err := checkRange(src, dst, g.NumNodes()); err != nil {
		return Result{}, err
	}
	if src == dst {
		return trivial(src, opts, start), nil
	}
	h := func(v uint32) uint64 { return a.h.estimate(v, dst) }

	var res Result
	ws.Reset()
	ws.Set(src, 0, NoNode, NoNode)
	hs := h(src)
	ws.SetAux(src, hs)
	ws.Heap.Push(hs, src)
	for ws.Heap.Len() > 0 {
		it := ws.Heap.Pop()
		u := it.Node
		if ws.Settled(u) {
			continue
		}
		ws.MarkSettled(u)
		res.Stats.NodesSettled++
		if opts.RecordSettled {
			res.Settled = append(res.Settled, u)
		}
		if u == dst {
			break
		}
		du := ws.Dist(u)
		for i := g.Offsets[u]; i < g.Offsets[u+1]; i++ {
			v := g.Targets[i]
			res.Stats.EdgesRelaxed++
			nd := du + uint64(g.Weights[i])
			if nd < ws.Dist(v) {
				// h is computed once per node per query and cached.
				var hv uint64
				if ws.Labelled(v) {
					hv = ws.Aux(v)
				} else {
					hv = h(v)
				}
				ws.Set(v, nd, u, i)
				ws.SetAux(v, hv)
				ws.Heap.Push(nd+hv, v)
			}
		}
	}
	if ws.Settled(dst) {
		res.Found = true
		res.Distance = ws.Dist(dst)
		res.Path = ws.PathTo(dst)
	}
	res.Stats.Duration = time.Since(start)
	return res, nil
}
