package graph

import (
	"bytes"
	"math/rand"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

// Small test graph:
//
//	0 -> 1 (10), 0 -> 2 (5)
//	1 -> 3 (1)
//	2 -> 1 (3), 2 -> 3 (9)
//	3 has no outgoing edges
func testGraph(t *testing.T) *Graph {
	t.Helper()
	lat := []float64{15.0, 15.1, 15.2, 15.3}
	lon := []float64{73.0, 73.1, 73.2, 73.3}
	edges := []Edge{
		{2, 1, 3},
		{0, 1, 10},
		{2, 3, 9},
		{1, 3, 1},
		{0, 2, 5},
	}
	g, err := Build(lat, lon, edges)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return g
}

func TestBuildCounts(t *testing.T) {
	g := testGraph(t)
	if g.NumNodes() != 4 {
		t.Errorf("NumNodes = %d, want 4", g.NumNodes())
	}
	if g.NumEdges() != 5 {
		t.Errorf("NumEdges = %d, want 5", g.NumEdges())
	}
}

func TestNeighbors(t *testing.T) {
	g := testGraph(t)
	cases := []struct {
		node        uint32
		wantTargets []uint32
		wantWeights []uint32
	}{
		{0, []uint32{1, 2}, []uint32{10, 5}},
		{1, []uint32{3}, []uint32{1}},
		{2, []uint32{1, 3}, []uint32{3, 9}},
		{3, []uint32{}, []uint32{}},
	}
	for _, c := range cases {
		tg, w := g.Neighbors(c.node)
		if len(tg) != len(c.wantTargets) || len(w) != len(c.wantWeights) {
			t.Fatalf("node %d: got %v/%v, want %v/%v", c.node, tg, w, c.wantTargets, c.wantWeights)
		}
		for i := range tg {
			if tg[i] != c.wantTargets[i] || w[i] != c.wantWeights[i] {
				t.Errorf("node %d edge %d: got (%d,%d), want (%d,%d)",
					c.node, i, tg[i], w[i], c.wantTargets[i], c.wantWeights[i])
			}
		}
	}
}

func TestBuildRejectsBadInput(t *testing.T) {
	if _, err := Build([]float64{1, 2}, []float64{1}, nil); err == nil {
		t.Error("expected error for lat/lon length mismatch")
	}
	if _, err := Build([]float64{1, 2}, []float64{1, 2}, []Edge{{0, 5, 1}}); err == nil {
		t.Error("expected error for out-of-range edge target")
	}
	if _, err := Build([]float64{1, 2}, []float64{1, 2}, []Edge{{7, 0, 1}}); err == nil {
		t.Error("expected error for out-of-range edge source")
	}
}

func TestRoundTripBuffer(t *testing.T) {
	g := testGraph(t)
	var buf bytes.Buffer
	if err := g.Write(&buf); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err := Read(&buf)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !reflect.DeepEqual(g, got) {
		t.Errorf("round trip mismatch:\n got %+v\nwant %+v", got, g)
	}
}

func TestRoundTripFile(t *testing.T) {
	g := testGraph(t)
	path := filepath.Join(t.TempDir(), "test.graph")
	if err := g.WriteFile(path); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	got, err := ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !reflect.DeepEqual(g, got) {
		t.Errorf("file round trip mismatch")
	}
}

func TestReadRejectsCorruptData(t *testing.T) {
	if _, err := Read(bytes.NewReader([]byte("not a graph file at all"))); err == nil {
		t.Error("expected error for bad magic")
	}

	g := testGraph(t)
	var buf bytes.Buffer
	if err := g.Write(&buf); err != nil {
		t.Fatal(err)
	}
	truncated := buf.Bytes()[:buf.Len()-10]
	if _, err := Read(bytes.NewReader(truncated)); err == nil {
		t.Error("expected error for truncated file")
	}
}

func TestBuildRejectsZeroWeight(t *testing.T) {
	if _, err := Build([]float64{1, 2}, []float64{1, 2}, []Edge{{0, 1, 0}}); err == nil {
		t.Error("expected error for zero-weight edge, got nil")
	}
}

// sortedEdges returns the edge multiset of g in a canonical order.
func sortedEdges(g *Graph) []Edge {
	es := g.Edges()
	sort.Slice(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.Weight < b.Weight
	})
	return es
}

func TestEdges(t *testing.T) {
	g := testGraph(t)
	want := []Edge{{0, 1, 10}, {0, 2, 5}, {1, 3, 1}, {2, 1, 3}, {2, 3, 9}}
	if got := g.Edges(); !reflect.DeepEqual(got, want) {
		t.Errorf("Edges() = %v, want %v", got, want)
	}
}

func TestReverseHandBuilt(t *testing.T) {
	g := testGraph(t)
	r := g.Reverse()
	if err := r.Validate(); err != nil {
		t.Fatalf("reversed graph invalid: %v", err)
	}
	// Original: 0->1(10) 0->2(5) 1->3(1) 2->1(3) 2->3(9).
	// Reversed, sources ascending within each node:
	cases := []struct {
		node        uint32
		wantTargets []uint32
		wantWeights []uint32
	}{
		{0, []uint32{}, []uint32{}},
		{1, []uint32{0, 2}, []uint32{10, 3}},
		{2, []uint32{0}, []uint32{5}},
		{3, []uint32{1, 2}, []uint32{1, 9}},
	}
	for _, c := range cases {
		tg, w := r.Neighbors(c.node)
		if !reflect.DeepEqual(append([]uint32{}, tg...), c.wantTargets) ||
			!reflect.DeepEqual(append([]uint32{}, w...), c.wantWeights) {
			t.Errorf("reverse node %d: got %v/%v, want %v/%v", c.node, tg, w, c.wantTargets, c.wantWeights)
		}
	}
	if &r.Lat[0] != &g.Lat[0] || &r.Lon[0] != &g.Lon[0] {
		t.Error("Reverse should share Lat/Lon with the original graph by reference")
	}
}

func TestReverseTwiceIsSameMultiset(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	const n = 200
	lat := make([]float64, n)
	lon := make([]float64, n)
	var edges []Edge
	for i := 0; i < 1500; i++ {
		// Includes self-loops and parallel edges on purpose.
		edges = append(edges, Edge{uint32(rng.Intn(n)), uint32(rng.Intn(n)), uint32(1 + rng.Intn(1000))})
	}
	g, err := Build(lat, lon, edges)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	rr := g.Reverse().Reverse()
	if rr.NumNodes() != g.NumNodes() || rr.NumEdges() != g.NumEdges() {
		t.Fatalf("double reverse: %d nodes/%d edges, want %d/%d",
			rr.NumNodes(), rr.NumEdges(), g.NumNodes(), g.NumEdges())
	}
	if !reflect.DeepEqual(sortedEdges(rr), sortedEdges(g)) {
		t.Error("double reverse changed the edge multiset")
	}
	if !reflect.DeepEqual(rr.Offsets, g.Offsets) {
		t.Error("double reverse changed per-node out-degrees")
	}
}

func TestReverseEmpty(t *testing.T) {
	g, err := Build(nil, nil, nil)
	if err != nil {
		t.Fatalf("Build empty: %v", err)
	}
	if r := g.Reverse(); r.NumNodes() != 0 || r.NumEdges() != 0 || r.Validate() != nil {
		t.Errorf("Reverse of empty graph: %d nodes, %d edges, validate=%v", r.NumNodes(), r.NumEdges(), r.Validate())
	}
}
