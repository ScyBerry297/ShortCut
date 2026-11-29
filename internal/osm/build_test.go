package osm

import (
	"testing"

	"github.com/ScyBerry297/routing-engine/internal/geo"
	"github.com/ScyBerry297/routing-engine/internal/graph"
)

// A hand-built network (coordinates about 100 m apart near Goa):
//
//	1 --- 2 --- 3          residential, two-way
//	      |
//	      4 ===> 5         4->5 oneway primary; 5->2 oneway back closes a loop
//	9 ---> 10             a one-way trap: reachable from nowhere useful
//	2 ... 7               footway, not drivable
func testElements() ([]Way, []Node) {
	nodes := []Node{
		{1, 15.000, 73.000}, {2, 15.000, 73.001}, {3, 15.000, 73.002},
		{4, 14.999, 73.001}, {5, 14.999, 73.002},
		{7, 15.001, 73.001},
		{9, 15.010, 73.010}, {10, 15.010, 73.011},
	}
	ways := []Way{
		{ID: 100, Refs: []int64{1, 2, 3}, Tags: tg("highway", "residential")},
		{ID: 101, Refs: []int64{2, 4}, Tags: tg("highway", "residential")},
		{ID: 102, Refs: []int64{4, 5}, Tags: tg("highway", "primary", "oneway", "yes")},
		{ID: 103, Refs: []int64{3, 5}, Tags: tg("highway", "primary", "oneway", "-1")}, // 5 -> 3 only
		{ID: 104, Refs: []int64{2, 7}, Tags: tg("highway", "footway")},
		{ID: 105, Refs: []int64{9, 10}, Tags: tg("highway", "residential", "oneway", "yes")},
		{ID: 106, Refs: []int64{3, 99}, Tags: tg("highway", "residential")}, // node 99 missing (clipped)
		{ID: 107, Refs: []int64{1}, Tags: tg("highway", "residential")},     // degenerate
	}
	return ways, nodes
}

func edgeSet(g *graph.Graph) map[[2]uint32]uint32 {
	m := map[[2]uint32]uint32{}
	for _, e := range g.Edges() {
		m[[2]uint32{e.From, e.To}] = e.Weight
	}
	return m
}

func TestFromElements(t *testing.T) {
	ways, nodes := testElements()
	g, st, err := FromElements(ways, nodes)
	if err != nil {
		t.Fatalf("FromElements: %v", err)
	}
	if st.WaysSeen != 8 || st.WaysKept != 6 {
		t.Errorf("ways seen/kept = %d/%d, want 8/6", st.WaysSeen, st.WaysKept)
	}
	if st.NodesMissing != 1 {
		t.Errorf("NodesMissing = %d, want 1 (node 99)", st.NodesMissing)
	}
	// Largest SCC is {1,2,3,4,5}; node IDs follow OSM ID order: 1..5 -> 0..4.
	if g.NumNodes() != 5 {
		t.Fatalf("nodes = %d, want 5", g.NumNodes())
	}
	es := edgeSet(g)
	want := [][2]uint32{{0, 1}, {1, 0}, {1, 2}, {2, 1}, {1, 3}, {3, 1}, {3, 4}, {4, 2}}
	if len(es) != len(want) {
		t.Errorf("edges = %v, want exactly %v", es, want)
	}
	for _, e := range want {
		if _, ok := es[e]; !ok {
			t.Errorf("missing edge %v", e)
		}
	}
	if _, ok := es[[2]uint32{4, 3}]; ok {
		t.Error("edge 5->4 must not exist (oneway=yes on 4->5)")
	}
	if g.Lat[0] != 15.000 || g.Lon[0] != 73.000 {
		t.Errorf("node 0 coords = (%v,%v), want OSM node 1 (15, 73)", g.Lat[0], g.Lon[0])
	}
	// About 107.5 m at 30 km/h = 12.9 s.
	if w := es[[2]uint32{0, 1}]; w < 12800 || w > 13000 {
		t.Errorf("weight 1->2 = %d ms, want about 12900", w)
	}
	if st.Components < 3 {
		t.Errorf("components = %d, want at least 3 (main, 9, 10)", st.Components)
	}
}

func TestFromElementsDeduplicatesParallelEdges(t *testing.T) {
	nodes := []Node{{1, 0, 0}, {2, 0, 0.001}}
	ways := []Way{
		{ID: 1, Refs: []int64{1, 2}, Tags: tg("highway", "residential")},
		{ID: 2, Refs: []int64{1, 2}, Tags: tg("highway", "primary")}, // faster duplicate
	}
	g, _, err := FromElements(ways, nodes)
	if err != nil {
		t.Fatal(err)
	}
	if g.NumEdges() != 2 {
		t.Fatalf("edges = %d, want 2 after dedup", g.NumEdges())
	}
	_, w := g.Neighbors(0)
	want := WeightMillis(geo.HaversineMeters(0, 0, 0, 0.001), SpeedPrimary)
	if w[0] != want {
		t.Errorf("kept weight %d, want %d (the faster primary edge)", w[0], want)
	}
}

func TestFromFileFixture(t *testing.T) {
	g, st, err := FromFile(fixturePBF, 2)
	if err != nil {
		t.Fatalf("FromFile: %v", err)
	}
	if st.WaysKept == 0 || st.WaysKept > st.WaysSeen {
		t.Errorf("ways kept %d of %d", st.WaysKept, st.WaysSeen)
	}
	if g.NumNodes() < 1000 || g.NumNodes() > st.NodesReferenced {
		t.Errorf("final nodes %d, referenced %d: implausible", g.NumNodes(), st.NodesReferenced)
	}
	comp, count := g.StronglyConnectedComponents()
	if count != 1 {
		t.Errorf("final graph has %d SCCs, want 1", count)
	}
	_ = comp
	for i, w := range g.Weights {
		if w < 1 {
			t.Fatalf("edge %d weight %d < 1", i, w)
		}
	}
	// Andorra lies roughly in lat 42.4..42.7, lon 1.4..1.8.
	for v := 0; v < g.NumNodes(); v++ {
		if g.Lat[v] < 42.3 || g.Lat[v] > 42.7 || g.Lon[v] < 1.3 || g.Lon[v] > 1.9 {
			t.Fatalf("node %d at (%v,%v) is outside Andorra", v, g.Lat[v], g.Lon[v])
		}
	}
	// Determinism: building twice gives identical arrays.
	g2, _, err := FromFile(fixturePBF, 7)
	if err != nil {
		t.Fatal(err)
	}
	if !equalGraphs(g, g2) {
		t.Error("two builds of the same file differ")
	}
}

func equalGraphs(a, b *graph.Graph) bool {
	if a.NumNodes() != b.NumNodes() || a.NumEdges() != b.NumEdges() {
		return false
	}
	for i := range a.Offsets {
		if a.Offsets[i] != b.Offsets[i] {
			return false
		}
	}
	for i := range a.Targets {
		if a.Targets[i] != b.Targets[i] || a.Weights[i] != b.Weights[i] {
			return false
		}
	}
	for i := range a.Lat {
		if a.Lat[i] != b.Lat[i] || a.Lon[i] != b.Lon[i] {
			return false
		}
	}
	return true
}
