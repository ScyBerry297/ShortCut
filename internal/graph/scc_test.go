package graph

import (
	"math/rand"
	"testing"
)

func mustBuild(t *testing.T, n int, edges []Edge) *Graph {
	t.Helper()
	g, err := Build(make([]float64, n), make([]float64, n), edges)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestSCCHandBuilt(t *testing.T) {
	// Cycle 0->1->2->0 (size 3), one-way trap 2->3->4->3 (size 2 {3,4}),
	// isolated 5, and 6->0 (6 can enter but never be reached).
	g := mustBuild(t, 7, []Edge{
		{0, 1, 1}, {1, 2, 1}, {2, 0, 1},
		{2, 3, 1}, {3, 4, 1}, {4, 3, 1},
		{6, 0, 1},
	})
	comp, count := g.StronglyConnectedComponents()
	if count != 4 {
		t.Fatalf("count = %d, want 4 ({0,1,2}, {3,4}, {5}, {6})", count)
	}
	if comp[0] != comp[1] || comp[1] != comp[2] || comp[3] != comp[4] || comp[0] == comp[3] || comp[5] == comp[6] {
		t.Errorf("unexpected components %v", comp)
	}
	keep := g.LargestSCC()
	want := []bool{true, true, true, false, false, false, false}
	for i := range want {
		if keep[i] != want[i] {
			t.Errorf("LargestSCC[%d] = %v, want %v", i, keep[i], want[i])
		}
	}
	sub, remap := g.Induced(keep)
	if sub.NumNodes() != 3 || sub.NumEdges() != 3 {
		t.Errorf("induced: %d nodes %d edges, want 3/3", sub.NumNodes(), sub.NumEdges())
	}
	if remap[3] != ^uint32(0) || remap[2] != 2 {
		t.Errorf("remap = %v", remap)
	}
	if err := sub.Validate(); err != nil {
		t.Error(err)
	}
}

// reach returns the set of nodes reachable from s by BFS.
func reach(g *Graph, s uint32) []bool {
	seen := make([]bool, g.NumNodes())
	q := []uint32{s}
	seen[s] = true
	for len(q) > 0 {
		u := q[0]
		q = q[1:]
		ts, _ := g.Neighbors(u)
		for _, v := range ts {
			if !seen[v] {
				seen[v] = true
				q = append(q, v)
			}
		}
	}
	return seen
}

// TestSCCMatchesReachability checks Tarjan against the definition: u and v
// share a component iff each reaches the other.
func TestSCCMatchesReachability(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for trial := 0; trial < 30; trial++ {
		n := 5 + rng.Intn(40)
		var edges []Edge
		for i := 0; i < n*2; i++ {
			edges = append(edges, Edge{uint32(rng.Intn(n)), uint32(rng.Intn(n)), 1})
		}
		g := mustBuild(t, n, edges)
		comp, _ := g.StronglyConnectedComponents()
		r := make([][]bool, n)
		for v := 0; v < n; v++ {
			r[v] = reach(g, uint32(v))
		}
		for u := 0; u < n; u++ {
			for v := 0; v < n; v++ {
				same := r[u][v] && r[v][u]
				if same != (comp[u] == comp[v]) {
					t.Fatalf("trial %d: nodes %d,%d mutual reachability %v but same component %v", trial, u, v, same, comp[u] == comp[v])
				}
			}
		}
	}
}

func TestSCCDeepChainNoStackOverflow(t *testing.T) {
	const n = 1_000_000
	edges := make([]Edge, 0, n)
	for i := 0; i < n-1; i++ {
		edges = append(edges, Edge{uint32(i), uint32(i + 1), 1})
	}
	edges = append(edges, Edge{n - 1, 0, 1})
	g := mustBuild(t, n, edges)
	_, count := g.StronglyConnectedComponents()
	if count != 1 {
		t.Errorf("one big cycle: count = %d, want 1", count)
	}
}
