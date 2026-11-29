package ch

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/ScyBerry297/routing-engine/internal/algo"
	"github.com/ScyBerry297/routing-engine/internal/graph"
	"github.com/ScyBerry297/routing-engine/internal/testgraphs"
)

var E = testgraphs.E

func mustGraph(t *testing.T, n int, edges ...graph.Edge) *graph.Graph {
	t.Helper()
	g, err := graph.Build(make([]float64, n), make([]float64, n), edges)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// shortcutSet lists the shortcuts of h as "from->to(weight)/middle" strings.
func shortcutSet(h *Hierarchy) []string {
	var out []string
	for u := 0; u < h.NumNodes(); u++ {
		for i := h.UpOffsets[u]; i < h.UpOffsets[u+1]; i++ {
			if m := h.UpMiddles[i]; m != NoMiddle {
				out = append(out, fmt.Sprintf("%d->%d(%d)/%d", u, h.UpTargets[i], h.UpWeights[i], m))
			}
		}
		for i := h.DownOffsets[u]; i < h.DownOffsets[u+1]; i++ {
			if m := h.DownMiddles[i]; m != NoMiddle {
				out = append(out, fmt.Sprintf("%d->%d(%d)/%d", h.DownSources[i], u, h.DownWeights[i], m))
			}
		}
	}
	sort.Strings(out)
	return out
}

func TestHandBuiltShortcuts(t *testing.T) {
	p := DefaultParams()
	cases := []struct {
		name  string
		g     *graph.Graph
		order []uint32
		want  []string
	}{
		{
			name:  "path, middle first",
			g:     mustGraph(t, 3, E(0, 1, 2), E(1, 0, 2), E(1, 2, 3), E(2, 1, 3)),
			order: []uint32{1, 0, 2},
			want:  []string{"0->2(5)/1", "2->0(5)/1"},
		},
		{
			name:  "path, ends first",
			g:     mustGraph(t, 3, E(0, 1, 2), E(1, 0, 2), E(1, 2, 3), E(2, 1, 3)),
			order: []uint32{0, 2, 1},
			want:  nil,
		},
		{
			// 0->1->3 costs 2, 0->2->3 costs 6.
			name:  "diamond, cheap middle first",
			g:     mustGraph(t, 4, E(0, 1, 1), E(1, 3, 1), E(0, 2, 1), E(2, 3, 5)),
			order: []uint32{1, 2, 0, 3},
			want:  []string{"0->3(2)/1"}, // contracting 2 finds witness 0->3 (2) <= 6
		},
		{
			name:  "diamond, expensive middle first",
			g:     mustGraph(t, 4, E(0, 1, 1), E(1, 3, 1), E(0, 2, 1), E(2, 3, 5)),
			order: []uint32{2, 1, 0, 3},
			want:  []string{"0->3(2)/1"}, // 0->1->3 witnesses 0->2->3; then 1 needs one
		},
		{
			name:  "star, centre first",
			g:     mustGraph(t, 4, E(0, 1, 1), E(1, 0, 1), E(0, 2, 2), E(2, 0, 2), E(0, 3, 3), E(3, 0, 3)),
			order: []uint32{0, 1, 2, 3},
			want: []string{"1->2(3)/0", "1->3(4)/0", "2->1(3)/0", "2->3(5)/0",
				"3->1(4)/0", "3->2(5)/0"},
		},
		{
			name:  "star, leaves first",
			g:     mustGraph(t, 4, E(0, 1, 1), E(1, 0, 1), E(0, 2, 2), E(2, 0, 2), E(0, 3, 3), E(3, 0, 3)),
			order: []uint32{1, 2, 3, 0},
			want:  nil,
		},
		{
			// A direct edge 0->2 of weight 4 is a witness for 0->1->2 (5).
			name:  "existing edge is a witness",
			g:     mustGraph(t, 3, E(0, 1, 2), E(1, 2, 3), E(0, 2, 4)),
			order: []uint32{1, 0, 2},
			want:  nil,
		},
		{
			// A direct edge 0->2 of weight 9 is replaced by the cheaper shortcut.
			name:  "shortcut replaces worse parallel edge",
			g:     mustGraph(t, 3, E(0, 1, 2), E(1, 2, 3), E(0, 2, 9)),
			order: []uint32{1, 0, 2},
			want:  []string{"0->2(5)/1"},
		},
	}
	for _, c := range cases {
		h, _, err := build(c.g, p, c.order)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := shortcutSet(h); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: shortcuts %v, want %v", c.name, got, c.want)
		}
		if err := h.Verify(); err != nil {
			t.Errorf("%s: Verify: %v", c.name, err)
		}
		checkAgainstDijkstra(t, c.name, c.g, h, allPairs(c.g.NumNodes()))
	}
}

func allPairs(n int) [][2]uint32 {
	var out [][2]uint32
	for s := 0; s < n; s++ {
		for t := 0; t < n; t++ {
			out = append(out, [2]uint32{uint32(s), uint32(t)})
		}
	}
	return out
}

// checkAgainstDijkstra runs CH with and without stall-on-demand and checks
// distance, reachability and path validity against Dijkstra.
func checkAgainstDijkstra(t *testing.T, name string, g *graph.Graph, h *Hierarchy, pairs [][2]uint32) {
	t.Helper()
	oracle := algo.NewDijkstra(g)
	for _, stall := range []bool{false, true} {
		r := NewRouter(h, stall)
		for _, p := range pairs {
			want, err := oracle.Query(p[0], p[1], algo.Options{})
			if err != nil {
				t.Fatal(err)
			}
			got, err := r.Query(p[0], p[1], algo.Options{RecordSettled: p[0]%5 == 0})
			if err != nil {
				t.Fatalf("%s stall=%v %d->%d: %v", name, stall, p[0], p[1], err)
			}
			if got.Found != want.Found || got.Distance != want.Distance {
				t.Fatalf("%s stall=%v %d->%d: found=%v dist=%d, want found=%v dist=%d (Dijkstra)",
					name, stall, p[0], p[1], got.Found, got.Distance, want.Found, want.Distance)
			}
			if got.Found {
				c, err := testgraphs.PathCost(g, got.Path, p[0], p[1])
				if err != nil {
					t.Fatalf("%s stall=%v %d->%d: unpacked path invalid: %v (path %v)", name, stall, p[0], p[1], err, got.Path)
				}
				if c != got.Distance {
					t.Fatalf("%s stall=%v %d->%d: unpacked path costs %d, distance %d", name, stall, p[0], p[1], c, got.Distance)
				}
			}
		}
	}
}

func TestRandomGraphs(t *testing.T) {
	for seed := int64(1); seed <= 8; seed++ {
		g := testgraphs.Random(200, 600+int(seed)*80, 50, seed)
		h, _, err := Build(g, DefaultParams())
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Verify(); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		checkAgainstDijkstra(t, fmt.Sprintf("random-%d", seed), g, h, testgraphs.Pairs(200, 400, seed))
	}
}

func TestGridGraphs(t *testing.T) {
	for _, c := range []struct {
		w, h int
		maxW uint32
	}{{25, 25, 1}, {25, 25, 20}, {40, 10, 3}} {
		g := testgraphs.Grid(c.w, c.h, c.maxW, int64(c.w+int(c.maxW)))
		h, _, err := Build(g, DefaultParams())
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Verify(); err != nil {
			t.Fatal(err)
		}
		checkAgainstDijkstra(t, fmt.Sprintf("grid-%dx%d-w%d", c.w, c.h, c.maxW), g, h, testgraphs.Pairs(g.NumNodes(), 400, 3))
	}
}

// TestTinyWitnessLimit: with a settle limit of 1 or 2, witness searches
// almost never find witnesses, so many unnecessary shortcuts are added, but
// every distance must still be exact.
func TestTinyWitnessLimit(t *testing.T) {
	graphs := map[string]*graph.Graph{
		"random": testgraphs.Random(150, 600, 30, 42),
		"grid":   testgraphs.Grid(15, 15, 10, 42),
	}
	for name, g := range graphs {
		base, _, err := Build(g, DefaultParams())
		if err != nil {
			t.Fatal(err)
		}
		for _, limit := range []int{1, 2} {
			p := DefaultParams()
			p.WitnessSettleLimit = limit
			h, st, err := Build(g, p)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.Verify(); err != nil {
				t.Fatal(err)
			}
			if st.Shortcuts < base.NumShortcuts() {
				t.Errorf("%s limit %d: %d shortcuts, expected at least the %d of the default limit", name, limit, st.Shortcuts, base.NumShortcuts())
			}
			checkAgainstDijkstra(t, fmt.Sprintf("%s-limit%d", name, limit), g, h, testgraphs.Pairs(g.NumNodes(), 300, int64(limit)))
		}
	}
}

func TestPriorityVariantsStayCorrect(t *testing.T) {
	g := testgraphs.Grid(20, 20, 9, 5)
	variants := []Params{
		{WitnessSettleLimit: 500, EdgeDiff: 1, ContractedNeighbors: 1},
		{WitnessSettleLimit: 500, EdgeDiff: 1},
		{WitnessSettleLimit: 500, EdgeDiff: 2, ContractedNeighbors: 1, Level: 1, RecomputeNeighbors: true},
		{WitnessSettleLimit: 0, EdgeDiff: 1, ContractedNeighbors: 1, Level: 1, RecomputeNeighbors: false},
	}
	for i, p := range variants {
		h, _, err := Build(g, p)
		if err != nil {
			t.Fatal(err)
		}
		checkAgainstDijkstra(t, fmt.Sprintf("variant-%d", i), g, h, testgraphs.Pairs(400, 200, int64(i)))
	}
}

func TestRealFixture(t *testing.T) {
	g, err := testgraphs.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	h, st, err := Build(g, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("fixture: %d nodes, %d edges, %d shortcuts (%.2fx edges), build %v, %d witness searches, %d limit hits",
		g.NumNodes(), g.NumEdges(), st.Shortcuts, float64(st.Shortcuts)/float64(g.NumEdges()), st.Duration, st.WitnessSearches, st.WitnessLimitHits)
	if err := h.Verify(); err != nil {
		t.Fatal(err)
	}
	if err := h.Matches(g.NumNodes(), g.NumEdges()); err != nil {
		t.Fatal(err)
	}
	n := 3000
	if testing.Short() {
		n = 300
	}
	checkAgainstDijkstra(t, "andorra", g, h, testgraphs.Pairs(g.NumNodes(), n, 77))

	// CH should settle far fewer nodes than Dijkstra on a road network.
	d, r := algo.NewDijkstra(g), NewRouter(h, false)
	var sd, sc int
	for _, p := range testgraphs.Pairs(g.NumNodes(), 300, 1) {
		a, _ := d.Query(p[0], p[1], algo.Options{})
		b, _ := r.Query(p[0], p[1], algo.Options{})
		sd += a.Stats.NodesSettled
		sc += b.Stats.NodesSettled
	}
	t.Logf("settled over 300 queries: dijkstra=%d ch=%d (%.1fx)", sd, sc, float64(sd)/float64(sc))
	if sc*5 > sd {
		t.Errorf("CH settled %d nodes vs Dijkstra %d; expected at least 5x fewer on a road graph", sc, sd)
	}
}

func TestDeterministicPreprocessing(t *testing.T) {
	g, err := testgraphs.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := Build(g, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Build(g, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Error("two preprocessing runs produced different hierarchies")
	}
}

func TestSerializationRoundTrip(t *testing.T) {
	g := testgraphs.Grid(12, 12, 7, 1)
	h, _, err := Build(g, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := h.Write(&buf); err != nil {
		t.Fatal(err)
	}
	got, err := Read(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !reflect.DeepEqual(h, got) {
		t.Error("buffer round trip changed the hierarchy")
	}
	path := filepath.Join(t.TempDir(), "x.ch")
	if err := h.WriteFile(path); err != nil {
		t.Fatal(err)
	}
	got2, err := ReadFile(path)
	if err != nil || !reflect.DeepEqual(h, got2) {
		t.Errorf("file round trip: err=%v equal=%v", err, reflect.DeepEqual(h, got2))
	}

	empty, _, err := Build(mustGraph(t, 0), DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := empty.Write(&buf); err != nil {
		t.Fatal(err)
	}
	if e2, err := Read(&buf); err != nil || e2.NumNodes() != 0 {
		t.Errorf("empty hierarchy round trip: %v", err)
	}
}

func TestReadRejectsCorruptFiles(t *testing.T) {
	g := testgraphs.Grid(6, 6, 4, 2)
	h, _, err := Build(g, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := h.Write(&buf); err != nil {
		t.Fatal(err)
	}
	good := buf.Bytes()
	const hdr = 24
	n := h.NumNodes()
	rankOff := hdr
	upOffsetsOff := rankOff + 4*n
	upTargetsOff := upOffsetsOff + 4*(n+1)

	put := func(b []byte, off int, v uint32) []byte {
		c := bytes.Clone(b)
		c[off], c[off+1], c[off+2], c[off+3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
		return c
	}
	swapRanks := bytes.Clone(good)
	copy(swapRanks[rankOff:rankOff+4], good[rankOff+4:rankOff+8])
	copy(swapRanks[rankOff+4:rankOff+8], good[rankOff:rankOff+4])
	cases := map[string][]byte{
		"bad magic":          append([]byte("XXXX"), good[4:]...),
		"bad version":        put(good, 4, 99),
		"truncated":          good[:len(good)-7],
		"huge count":         put(good, 8, 1<<31),
		"duplicate rank":     put(good, rankOff, h.Rank[1]),
		"target range":       put(good, upTargetsOff, uint32(n+5)),
		"offsets":            put(good, upOffsetsOff+4, 1<<20),
		"rank swap breaking": swapRanks,
	}
	for name, data := range cases {
		if _, err := Read(bytes.NewReader(data)); err == nil {
			// A swap of two ranks can be harmless only if neither node has
			// edges between them in the wrong direction; on this grid it is not.
			t.Errorf("%s: Read accepted a corrupt file", name)
		}
	}
	if err := h.Matches(n, g.NumEdges()+1); err == nil {
		t.Error("Matches accepted a different edge count")
	}
}

func TestQueryEdgeCases(t *testing.T) {
	g := testgraphs.Grid(4, 4, 3, 1)
	h, _, _ := Build(g, DefaultParams())
	r := NewRouter(h, true)
	res, err := r.Query(5, 5, algo.Options{RecordSettled: true})
	if err != nil || !res.Found || res.Distance != 0 || len(res.Path) != 1 || res.Path[0] != 5 {
		t.Errorf("src==dst: %+v, %v", res, err)
	}
	if _, err := r.Query(0, 16, algo.Options{}); !errors.Is(err, algo.ErrNodeOutOfRange) {
		t.Errorf("out of range: err = %v, want ErrNodeOutOfRange", err)
	}
	res, _ = r.Query(0, 15, algo.Options{RecordSettled: true})
	if len(res.Settled)+len(res.SettledBackward) != res.Stats.NodesSettled {
		t.Errorf("recorded %d+%d settled, NodesSettled %d", len(res.Settled), len(res.SettledBackward), res.Stats.NodesSettled)
	}
}

func TestOverflowDetected(t *testing.T) {
	const big = 3_000_000_000
	g := mustGraph(t, 3, E(0, 1, big), E(1, 2, big))
	if _, _, err := build(g, DefaultParams(), []uint32{1, 0, 2}); err == nil {
		t.Error("expected an overflow error for a 6e9 ms shortcut")
	}
}

func BenchmarkCHQuery(b *testing.B) {
	for _, stall := range []bool{false, true} {
		b.Run(fmt.Sprintf("stall=%v", stall), func(b *testing.B) {
			g, err := testgraphs.Fixture()
			if err != nil {
				b.Fatal(err)
			}
			h, _, err := Build(g, DefaultParams())
			if err != nil {
				b.Fatal(err)
			}
			r := NewRouter(h, stall)
			pairs := testgraphs.Pairs(g.NumNodes(), 1000, 99)
			i := 0
			for b.Loop() {
				p := pairs[i%len(pairs)]
				i++
				if _, err := r.Query(p[0], p[1], algo.Options{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
