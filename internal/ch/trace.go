package ch

import (
	"fmt"

	"github.com/ScyBerry297/routing-engine/internal/algo"
)

// TraceNode is one node settled by a CH search, with enough context to draw
// the search as a tree that climbs the hierarchy.
type TraceNode struct {
	Node uint32
	// Parent is the index (in the same direction's list) of the node this one
	// was reached from, or -1 for the search root.
	Parent int
	// Shortcut reports whether the edge from Parent is a shortcut (an edge
	// that stands for a whole stretch of road) rather than one road segment.
	Shortcut bool
	// Rank is the node's importance as a fraction in [0,1): the share of all
	// nodes that were contracted before it. 0.99 means "top 1%".
	Rank float64
	// DistMS is the travel time from the search root, in milliseconds.
	DistMS uint64
	// UpEdges and UpShortcuts count the upward edges leaving the node, and how
	// many of them are shortcuts. These are the choices the search had here.
	UpEdges     int
	UpShortcuts int
}

// Trace explains one CH query: what each of the two upward searches did, where
// they met, and how the route found in the hierarchy unpacks into real roads.
type Trace struct {
	Forward  []TraceNode // settled by the search from the source, in settle order
	Backward []TraceNode // settled by the search from the target, in settle order
	// Meet is the node where the two searches met (the top of the up-down path).
	Meet     uint32
	MeetRank float64
	// TotalMS is the travel time of the route.
	TotalMS uint64
	// Stages[0] is the route as the hierarchy sees it: the nodes of the
	// shortest up-down path, joined by shortcuts. Each later stage replaces
	// every remaining shortcut by the two edges it bypasses. The last stage is
	// the route over real road segments only, equal to Result.Path.
	Stages [][]uint32
}

// Trace explains the query that was just answered by r. It must be called
// right after r.Query(src, dst, ...) with res from that call, and res must
// have been recorded (algo.Options.RecordSettled). The router reuses its
// workspaces on the next query, so the trace has to be taken immediately.
func (r *Router) Trace(res algo.Result) (*Trace, error) {
	if !res.Found || r.lastMeet == algo.NoNode {
		return nil, fmt.Errorf("ch: no route to trace")
	}
	h := r.h
	n := float64(h.NumNodes())

	t := &Trace{
		Meet:     r.lastMeet,
		MeetRank: float64(h.Rank[r.lastMeet]) / n,
		TotalMS:  res.Distance,
	}

	build := func(settled []uint32, ws *algo.Workspace, offsets, middles []uint32) []TraceNode {
		out := make([]TraceNode, 0, len(settled))
		index := make(map[uint32]int, len(settled))
		for i, v := range settled {
			tn := TraceNode{
				Node:   v,
				Parent: -1,
				Rank:   float64(h.Rank[v]) / n,
				DistMS: ws.Dist(v),
			}
			if p, e := ws.Parent(v); p != algo.NoNode {
				if pi, ok := index[p]; ok {
					tn.Parent = pi
					tn.Shortcut = middles[e] != NoMiddle
				}
			}
			for j := offsets[v]; j < offsets[v+1]; j++ {
				tn.UpEdges++
				if middles[j] != NoMiddle {
					tn.UpShortcuts++
				}
			}
			index[v] = i
			out = append(out, tn)
		}
		return out
	}
	t.Forward = build(res.Settled, r.fw, h.UpOffsets, h.UpMiddles)
	t.Backward = build(res.SettledBackward, r.bw, h.DownOffsets, h.DownMiddles)

	stages, err := r.unpackStages(t.Meet)
	if err != nil {
		return nil, err
	}
	t.Stages = stages
	return t, nil
}

// hierarchyEdges returns the edges of the shortest up-down path in order from
// the source to the target: the forward parent chain up to meet, then the
// backward parent chain down from meet.
func (r *Router) hierarchyEdges(meet uint32) []edge {
	h := r.h
	var up []edge
	for x := meet; ; {
		p, e := r.fw.Parent(x)
		if p == algo.NoNode {
			break
		}
		up = append(up, edge{p, x, h.UpWeights[e], h.UpMiddles[e]})
		x = p
	}
	for i, j := 0, len(up)-1; i < j; i, j = i+1, j-1 {
		up[i], up[j] = up[j], up[i]
	}
	for x := meet; ; {
		p, e := r.bw.Parent(x)
		if p == algo.NoNode {
			break
		}
		up = append(up, edge{x, p, h.DownWeights[e], h.DownMiddles[e]})
		x = p
	}
	return up
}

// unpackStages expands the hierarchy path one shortcut level at a time. Every
// stage is the node sequence of the whole route at that level of detail.
func (r *Router) unpackStages(meet uint32) ([][]uint32, error) {
	cur := r.hierarchyEdges(meet)
	if len(cur) == 0 {
		return [][]uint32{{meet}}, nil
	}
	nodes := func(edges []edge) []uint32 {
		out := make([]uint32, 0, len(edges)+1)
		out = append(out, edges[0].from)
		for _, e := range edges {
			out = append(out, e.to)
		}
		return out
	}
	stages := [][]uint32{nodes(cur)}
	for {
		hasShortcut := false
		for _, e := range cur {
			if e.middle != NoMiddle {
				hasShortcut = true
				break
			}
		}
		if !hasShortcut {
			return stages, nil
		}
		next := make([]edge, 0, 2*len(cur))
		for _, e := range cur {
			if e.middle == NoMiddle {
				next = append(next, e)
				continue
			}
			a, b, err := r.h.children(e)
			if err != nil {
				return nil, err
			}
			next = append(next, a, b)
		}
		cur = next
		stages = append(stages, nodes(cur))
	}
}
