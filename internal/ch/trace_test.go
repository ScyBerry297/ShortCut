package ch

import (
	"fmt"
	"testing"

	"github.com/ScyBerry297/routing-engine/internal/algo"
	"github.com/ScyBerry297/routing-engine/internal/graph"
	"github.com/ScyBerry297/routing-engine/internal/testgraphs"
)

// checkTrace runs every pair through a recording query and validates the
// trace against what the query returned.
func checkTrace(t *testing.T, name string, g *graph.Graph, h *Hierarchy, pairs [][2]uint32) {
	t.Helper()
	for _, stall := range []bool{false, true} {
		r := NewRouter(h, stall)
		traced := 0
		for _, p := range pairs {
			src, dst := p[0], p[1]
			if src == dst {
				continue
			}
			res, err := r.Query(src, dst, algo.Options{RecordSettled: true})
			if err != nil {
				t.Fatal(err)
			}
			if !res.Found {
				if _, err := r.Trace(res); err == nil {
					t.Fatalf("%s %d->%d: Trace of an unreachable pair should fail", name, src, dst)
				}
				continue
			}
			tr, err := r.Trace(res)
			if err != nil {
				t.Fatalf("%s stall=%v %d->%d: %v", name, stall, src, dst, err)
			}
			traced++
			where := fmt.Sprintf("%s stall=%v %d->%d", name, stall, src, dst)

			// The last stage is exactly the unpacked route.
			last := tr.Stages[len(tr.Stages)-1]
			if fmt.Sprint(last) != fmt.Sprint(res.Path) {
				t.Fatalf("%s: last stage %v != path %v", where, last, res.Path)
			}
			if tr.TotalMS != res.Distance {
				t.Fatalf("%s: trace total %d != distance %d", where, tr.TotalMS, res.Distance)
			}

			// Every stage runs src..dst and refines the previous one: its nodes
			// are a subsequence of the next stage.
			for i, st := range tr.Stages {
				if st[0] != src || st[len(st)-1] != dst {
					t.Fatalf("%s: stage %d runs %d..%d, want %d..%d", where, i, st[0], st[len(st)-1], src, dst)
				}
				if i > 0 && !isSubsequence(tr.Stages[i-1], st) {
					t.Fatalf("%s: stage %d is not a refinement of stage %d", where, i, i-1)
				}
			}

			// Stage 0 climbs to the meeting node and then descends.
			top := tr.Stages[0]
			meetAt := -1
			for i, v := range top {
				if v == tr.Meet {
					meetAt = i
				}
			}
			if meetAt < 0 {
				t.Fatalf("%s: meeting node %d is not on the hierarchy path %v", where, tr.Meet, top)
			}
			for i := 1; i <= meetAt; i++ {
				if h.Rank[top[i]] <= h.Rank[top[i-1]] {
					t.Fatalf("%s: hierarchy path does not climb before the meeting node: %v", where, top)
				}
			}
			for i := meetAt + 1; i < len(top); i++ {
				if h.Rank[top[i]] >= h.Rank[top[i-1]] {
					t.Fatalf("%s: hierarchy path does not descend after the meeting node: %v", where, top)
				}
			}

			// Search trees: roots first, parents precede children, distances grow.
			if len(tr.Forward) != len(res.Settled) || len(tr.Backward) != len(res.SettledBackward) {
				t.Fatalf("%s: trace lists %d/%d nodes, query settled %d/%d", where,
					len(tr.Forward), len(tr.Backward), len(res.Settled), len(res.SettledBackward))
			}
			for dir, list := range [][]TraceNode{tr.Forward, tr.Backward} {
				root := []uint32{src, dst}[dir]
				if len(list) == 0 || list[0].Node != root || list[0].Parent != -1 {
					t.Fatalf("%s: direction %d does not start at its root %d", where, dir, root)
				}
				for i, n := range list {
					if n.Rank < 0 || n.Rank >= 1 {
						t.Fatalf("%s: rank %v out of [0,1)", where, n.Rank)
					}
					if n.Parent >= i {
						t.Fatalf("%s: node %d has parent index %d >= its own index %d", where, n.Node, n.Parent, i)
					}
					if n.Parent >= 0 {
						par := list[n.Parent]
						if par.Rank >= n.Rank {
							t.Fatalf("%s: search moved from rank %v down to %v", where, par.Rank, n.Rank)
						}
						if par.DistMS >= n.DistMS {
							t.Fatalf("%s: distance did not grow along the tree (%d -> %d)", where, par.DistMS, n.DistMS)
						}
					}
					if n.UpShortcuts > n.UpEdges {
						t.Fatalf("%s: %d shortcuts among %d edges", where, n.UpShortcuts, n.UpEdges)
					}
				}
			}
		}
		if traced == 0 {
			t.Fatalf("%s: no pair produced a trace", name)
		}
	}
}

func isSubsequence(sub, full []uint32) bool {
	j := 0
	for _, v := range full {
		if j < len(sub) && sub[j] == v {
			j++
		}
	}
	return j == len(sub)
}

func TestTraceRandomAndGrid(t *testing.T) {
	for seed := int64(1); seed <= 4; seed++ {
		g := testgraphs.Random(150, 500, 40, seed)
		h, _, err := Build(g, DefaultParams())
		if err != nil {
			t.Fatal(err)
		}
		checkTrace(t, fmt.Sprintf("random-%d", seed), g, h, testgraphs.Pairs(150, 200, seed))
	}
	g := testgraphs.Grid(20, 20, 9, 5)
	h, _, err := Build(g, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	checkTrace(t, "grid", g, h, testgraphs.Pairs(g.NumNodes(), 300, 5))
}

func TestTraceRealFixture(t *testing.T) {
	g, err := testgraphs.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	h, _, err := Build(g, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	n := 400
	if testing.Short() {
		n = 60
	}
	checkTrace(t, "andorra", g, h, testgraphs.Pairs(g.NumNodes(), n, 11))

	// On a road graph the trace should actually show shortcuts being unpacked.
	r := NewRouter(h, false)
	deepest := 0
	for _, p := range testgraphs.Pairs(g.NumNodes(), 100, 3) {
		res, _ := r.Query(p[0], p[1], algo.Options{RecordSettled: true})
		if tr, err := r.Trace(res); err == nil && len(tr.Stages) > deepest {
			deepest = len(tr.Stages)
		}
	}
	if deepest < 3 {
		t.Errorf("deepest unpacking had only %d stages; expected nested shortcuts on a road graph", deepest)
	}
}

func TestTraceNeedsARoute(t *testing.T) {
	g := testgraphs.Grid(5, 5, 3, 1)
	h, _, err := Build(g, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	r := NewRouter(h, false)
	res, _ := r.Query(3, 3, algo.Options{RecordSettled: true})
	if _, err := r.Trace(res); err == nil {
		t.Error("Trace for src == dst should fail (there is no search to explain)")
	}
}
