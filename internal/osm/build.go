package osm

import (
	"bufio"
	"fmt"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/ScyBerry297/routing-engine/internal/geo"
	"github.com/ScyBerry297/routing-engine/internal/graph"
)

// Stats reports counts and timings for each stage of the build.
type Stats struct {
	WaysSeen        int // all ways in the file
	WaysKept        int // drivable ways
	NodesReferenced int // distinct node IDs referenced by drivable ways
	NodesMissing    int // referenced nodes absent from the file (clipped extracts)
	EdgesBuilt      int // directed edges after deduplication, before SCC
	Components      int // number of strongly connected components
	Nodes           int // nodes in the final graph (largest SCC)
	Edges           int // edges in the final graph

	WaysPass  time.Duration
	NodesPass time.Duration
	BuildTime time.Duration // edge generation + SCC + compaction
}

// wayAcc accumulates drivable ways compactly: all node references go into
// one flat slice, so ~1M ways cost a few slice headers, not 1M allocations.
type wayAcc struct {
	refs  []int64
	start []int // way i uses refs[start[i]:start[i+1]]
	dir   []Direction
	speed []float32
	seen  int
}

func (a *wayAcc) add(w Way) {
	a.seen++
	if len(w.Refs) < 2 || !IsDrivable(w.Tags) {
		return
	}
	if len(a.start) == 0 {
		a.start = append(a.start, 0)
	}
	a.refs = append(a.refs, w.Refs...)
	a.start = append(a.start, len(a.refs))
	a.dir = append(a.dir, OnewayDirection(w.Tags))
	a.speed = append(a.speed, float32(WaySpeed(w.Tags)))
}

func (a *wayAcc) numWays() int { return len(a.dir) }

// nodeTable maps the referenced OSM node IDs (sorted, unique) to their
// coordinates. Lookups are binary searches: no hash map over tens of
// millions of IDs is needed.
type nodeTable struct {
	ids      []int64
	lat, lon []float64
	has      []bool
}

func newNodeTable(refs []int64) *nodeTable {
	ids := slices.Clone(refs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	return &nodeTable{
		ids: ids,
		lat: make([]float64, len(ids)),
		lon: make([]float64, len(ids)),
		has: make([]bool, len(ids)),
	}
}

func (t *nodeTable) index(id int64) (int, bool) {
	return slices.BinarySearch(t.ids, id)
}

func (t *nodeTable) add(n Node) {
	if i, ok := t.index(n.ID); ok {
		t.lat[i], t.lon[i], t.has[i] = n.Lat, n.Lon, true
	}
}

// build generates edges, deduplicates them, and restricts the graph to its
// largest strongly connected component.
func build(a *wayAcc, t *nodeTable, st *Stats) (*graph.Graph, error) {
	start := time.Now()
	st.WaysSeen = a.seen
	st.WaysKept = a.numWays()
	st.NodesReferenced = len(t.ids)
	for _, h := range t.has {
		if !h {
			st.NodesMissing++
		}
	}

	var edges []graph.Edge
	for w := 0; w < a.numWays(); w++ {
		refs := a.refs[a.start[w]:a.start[w+1]]
		speed := float64(a.speed[w])
		for k := 0; k+1 < len(refs); k++ {
			i, _ := t.index(refs[k])
			j, _ := t.index(refs[k+1])
			if i == j || !t.has[i] || !t.has[j] {
				continue // repeated node or coordinates clipped away
			}
			length := geo.HaversineMeters(t.lat[i], t.lon[i], t.lat[j], t.lon[j])
			wt := WeightMillis(length, speed)
			if a.dir[w] != Backward {
				edges = append(edges, graph.Edge{From: uint32(i), To: uint32(j), Weight: wt})
			}
			if a.dir[w] != Forward {
				edges = append(edges, graph.Edge{From: uint32(j), To: uint32(i), Weight: wt})
			}
		}
	}

	// Parallel edges (two ways sharing a segment) are reduced to the
	// cheapest one. The sort makes the result independent of way order.
	sort.Slice(edges, func(x, y int) bool {
		a, b := edges[x], edges[y]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.Weight < b.Weight
	})
	edges = slices.CompactFunc(edges, func(a, b graph.Edge) bool { return a.From == b.From && a.To == b.To })
	st.EdgesBuilt = len(edges)

	full, err := graph.Build(t.lat, t.lon, edges)
	if err != nil {
		return nil, fmt.Errorf("osm: building graph: %w", err)
	}
	_, st.Components = full.StronglyConnectedComponents()
	g, _ := full.Induced(full.LargestSCC())
	if err := g.Validate(); err != nil {
		return nil, fmt.Errorf("osm: SCC subgraph invalid: %w", err)
	}
	st.Nodes, st.Edges = g.NumNodes(), g.NumEdges()
	st.BuildTime = time.Since(start)
	return g, nil
}

// FromElements builds the road graph from in-memory ways and nodes. It runs
// exactly the same pipeline as FromFile and exists for tests.
func FromElements(ways []Way, nodes []Node) (*graph.Graph, Stats, error) {
	var st Stats
	var a wayAcc
	for _, w := range ways {
		a.add(w)
	}
	t := newNodeTable(a.refs)
	for _, n := range nodes {
		t.add(n)
	}
	g, err := build(&a, t, &st)
	return g, st, err
}

// FromFile builds the road graph from a PBF file using two passes: ways
// first (to learn which nodes matter), then nodes (keeping coordinates only
// for referenced IDs). workers <= 0 uses all CPUs for block decoding.
func FromFile(path string, workers int) (*graph.Graph, Stats, error) {
	var st Stats
	var a wayAcc

	t0 := time.Now()
	if err := scanFile(path, ScanOptions{Ways: true, Workers: workers}, func(b *Block) error {
		for _, w := range b.Ways {
			a.add(w)
		}
		return nil
	}); err != nil {
		return nil, st, fmt.Errorf("osm: ways pass: %w", err)
	}
	st.WaysPass = time.Since(t0)
	if a.numWays() == 0 {
		return nil, st, fmt.Errorf("osm: %s contains no drivable ways", path)
	}

	t := newNodeTable(a.refs)
	t1 := time.Now()
	if err := scanFile(path, ScanOptions{Nodes: true, Workers: workers}, func(b *Block) error {
		for _, n := range b.Nodes {
			t.add(n)
		}
		return nil
	}); err != nil {
		return nil, st, fmt.Errorf("osm: nodes pass: %w", err)
	}
	st.NodesPass = time.Since(t1)

	g, err := build(&a, t, &st)
	return g, st, err
}

func scanFile(path string, opt ScanOptions, fn func(*Block) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return Scan(bufio.NewReaderSize(f, 1<<20), opt, fn)
}
