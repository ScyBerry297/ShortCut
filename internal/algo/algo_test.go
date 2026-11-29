package algo

import (
	"container/heap"
	"errors"
	"fmt"
	"math/rand"
	"sync/atomic"
	"testing"

	"github.com/ScyBerry297/routing-engine/internal/graph"
	"github.com/ScyBerry297/routing-engine/internal/testgraphs"
)

// routers returns one fresh instance of every baseline router for g.
func routers(g *graph.Graph) map[string]Router {
	rev := g.Reverse()
	heur := NewHeuristic(g)
	return map[string]Router{
		"dijkstra": NewDijkstra(g),
		"bidir":    NewBidirectional(g, rev),
		"astar":    NewAStar(g, heur),
	}
}

// diffTest checks every router against Dijkstra on the given pairs: same
// Found and Distance, and a valid path whose cost equals the distance.
func diffTest(t *testing.T, name string, g *graph.Graph, pairs [][2]uint32) {
	t.Helper()
	oracle := NewDijkstra(g)
	rs := routers(g)
	for i, p := range pairs {
		want, err := oracle.Query(p[0], p[1], Options{})
		if err != nil {
			t.Fatalf("%s pair %d: oracle error %v", name, i, err)
		}
		if want.Found {
			if c, err := testgraphs.PathCost(g, want.Path, p[0], p[1]); err != nil || c != want.Distance {
				t.Fatalf("%s pair %d: oracle path cost %d err %v, distance %d", name, i, c, err, want.Distance)
			}
		}
		for rname, r := range rs {
			got, err := r.Query(p[0], p[1], Options{RecordSettled: i%7 == 0})
			if err != nil {
				t.Fatalf("%s/%s pair %d: %v", name, rname, i, err)
			}
			if got.Found != want.Found || got.Distance != want.Distance {
				t.Fatalf("%s/%s %d->%d: found=%v dist=%d, want found=%v dist=%d (Dijkstra)",
					name, rname, p[0], p[1], got.Found, got.Distance, want.Found, want.Distance)
			}
			if got.Found {
				c, err := testgraphs.PathCost(g, got.Path, p[0], p[1])
				if err != nil {
					t.Fatalf("%s/%s %d->%d: invalid path: %v", name, rname, p[0], p[1], err)
				}
				if c != got.Distance {
					t.Fatalf("%s/%s %d->%d: path cost %d != distance %d", name, rname, p[0], p[1], c, got.Distance)
				}
			}
		}
	}
}

func TestHandBuilt(t *testing.T) {
	// 0 -> 1 (10), 0 -> 2 (5), 2 -> 1 (3), 1 -> 3 (1), 2 -> 3 (9); 4 isolated.
	g, err := graph.Build(make([]float64, 5), make([]float64, 5), []graph.Edge{
		testgraphs.E(0, 1, 10), testgraphs.E(0, 2, 5), testgraphs.E(2, 1, 3), testgraphs.E(1, 3, 1), testgraphs.E(2, 3, 9),
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		src, dst uint32
		found    bool
		dist     uint64
		path     []uint32
	}{
		{0, 3, true, 9, []uint32{0, 2, 1, 3}},
		{0, 1, true, 8, []uint32{0, 2, 1}},
		{2, 3, true, 4, []uint32{2, 1, 3}},
		{3, 0, false, 0, nil},
		{0, 4, false, 0, nil},
		{1, 1, true, 0, []uint32{1}},
	}
	for name, r := range routers(g) {
		for _, c := range cases {
			got, err := r.Query(c.src, c.dst, Options{})
			if err != nil {
				t.Fatalf("%s %d->%d: %v", name, c.src, c.dst, err)
			}
			if got.Found != c.found || got.Distance != c.dist || fmt.Sprint(got.Path) != fmt.Sprint(c.path) {
				t.Errorf("%s %d->%d: got found=%v dist=%d path=%v, want %v %d %v",
					name, c.src, c.dst, got.Found, got.Distance, got.Path, c.found, c.dist, c.path)
			}
		}
		if _, err := r.Query(0, 5, Options{}); !errors.Is(err, ErrNodeOutOfRange) {
			t.Errorf("%s: out-of-range dst: err = %v, want ErrNodeOutOfRange", name, err)
		}
		if _, err := r.Query(99, 0, Options{}); !errors.Is(err, ErrNodeOutOfRange) {
			t.Errorf("%s: out-of-range src: err = %v, want ErrNodeOutOfRange", name, err)
		}
	}
}

func TestDifferentialRandomGraphs(t *testing.T) {
	for seed := int64(1); seed <= 6; seed++ {
		g := testgraphs.Random(300, 900+int(seed)*100, 100, seed)
		diffTest(t, fmt.Sprintf("random-%d", seed), g, testgraphs.Pairs(g.NumNodes(), 300, seed))
	}
}

func TestDifferentialGrids(t *testing.T) {
	diffTest(t, "grid-unit", testgraphs.Grid(30, 30, 1, 1), testgraphs.Pairs(900, 300, 2))
	diffTest(t, "grid-random", testgraphs.Grid(30, 30, 50, 3), testgraphs.Pairs(900, 300, 4))
}

func TestDifferentialRealFixture(t *testing.T) {
	g, err := testgraphs.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	n := 2000
	if testing.Short() {
		n = 200
	}
	diffTest(t, "andorra", g, testgraphs.Pairs(g.NumNodes(), n, 11))
}

func TestBidirectionalSettlesFewerOnRealData(t *testing.T) {
	g, err := testgraphs.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	d, b, a := NewDijkstra(g), NewBidirectional(g, g.Reverse()), NewAStar(g, NewHeuristic(g))
	var sd, sb, sa int
	for _, p := range testgraphs.Pairs(g.NumNodes(), 200, 5) {
		rd, _ := d.Query(p[0], p[1], Options{})
		rb, _ := b.Query(p[0], p[1], Options{})
		ra, _ := a.Query(p[0], p[1], Options{})
		sd += rd.Stats.NodesSettled
		sb += rb.Stats.NodesSettled
		sa += ra.Stats.NodesSettled
	}
	t.Logf("settled over 200 queries: dijkstra=%d bidir=%d astar=%d", sd, sb, sa)
	if sb >= sd || sa >= sd {
		t.Errorf("expected bidir (%d) and A* (%d) to settle fewer nodes than Dijkstra (%d)", sb, sa, sd)
	}
}

func TestRecordSettled(t *testing.T) {
	g := testgraphs.Grid(10, 10, 5, 9)
	for name, r := range routers(g) {
		res, err := r.Query(0, 99, Options{RecordSettled: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(res.Settled) + len(res.SettledBackward); got != res.Stats.NodesSettled {
			t.Errorf("%s: recorded %d settled nodes, NodesSettled = %d", name, got, res.Stats.NodesSettled)
		}
		res2, _ := r.Query(0, 99, Options{})
		if res2.Settled != nil || res2.SettledBackward != nil {
			t.Errorf("%s: settled lists filled without RecordSettled", name)
		}
		if res.Stats.NodesSettled != res2.Stats.NodesSettled || res.Stats.EdgesRelaxed != res2.Stats.EdgesRelaxed {
			t.Errorf("%s: recording changed the counters", name)
		}
	}
	// Dijkstra settles in nondecreasing distance order.
	d := NewDijkstra(g)
	res, _ := d.Query(0, 99, Options{RecordSettled: true})
	o := NewDijkstra(g)
	prev := uint64(0)
	for _, v := range res.Settled {
		r, _ := o.Query(0, v, Options{})
		if r.Distance < prev {
			t.Fatalf("settle order not monotone at node %d", v)
		}
		prev = r.Distance
	}
}

func TestDeterministicCounters(t *testing.T) {
	g, err := testgraphs.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	pairs := testgraphs.Pairs(g.NumNodes(), 50, 3)
	a, b := routers(g), routers(g)
	for name := range a {
		for _, p := range pairs {
			ra, _ := a[name].Query(p[0], p[1], Options{})
			rb, _ := b[name].Query(p[0], p[1], Options{})
			if ra.Stats.NodesSettled != rb.Stats.NodesSettled || ra.Stats.EdgesRelaxed != rb.Stats.EdgesRelaxed {
				t.Fatalf("%s: counters differ between identical runs", name)
			}
		}
	}
}

func TestWorkspaceVersionWrap(t *testing.T) {
	g := testgraphs.Grid(5, 5, 3, 1)
	d := NewDijkstra(g)
	want, _ := d.Query(0, 24, Options{})
	d.ws.setCur(^uint32(0) - 1)
	for i := 0; i < 4; i++ { // crosses the wrap-around
		got, _ := d.Query(0, 24, Options{})
		if got.Distance != want.Distance || got.Stats.NodesSettled != want.Stats.NodesSettled {
			t.Fatalf("after wrap step %d: dist %d settled %d, want %d %d",
				i, got.Distance, got.Stats.NodesSettled, want.Distance, want.Stats.NodesSettled)
		}
	}
}

func TestSettleOrder(t *testing.T) {
	g := testgraphs.Grid(10, 10, 5, 2)
	d := NewDijkstra(g)
	all, err := d.SettleOrder(0, -1)
	if err != nil || len(all) != 100 || all[0] != 0 {
		t.Fatalf("SettleOrder(all): len %d err %v", len(all), err)
	}
	some, _ := d.SettleOrder(0, 17)
	if len(some) != 17 {
		t.Fatalf("SettleOrder(17) returned %d nodes", len(some))
	}
	for i := range some {
		if some[i] != all[i] {
			t.Fatalf("prefix mismatch at %d", i)
		}
	}
}

func TestBatchQueryMatchesSequential(t *testing.T) {
	g, err := testgraphs.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	pairs := testgraphs.Pairs(g.NumNodes(), 500, 21)
	rev := g.Reverse()
	seq := NewBidirectional(g, rev)
	for _, workers := range []int{1, 2, 4, 8} {
		res, err := BatchQuery(func() Router { return NewBidirectional(g, rev) }, pairs, workers, Options{})
		if err != nil {
			t.Fatal(err)
		}
		for i, p := range pairs {
			want, _ := seq.Query(p[0], p[1], Options{})
			if res[i].Distance != want.Distance || res[i].Found != want.Found {
				t.Fatalf("workers=%d pair %d: got %d, want %d", workers, i, res[i].Distance, want.Distance)
			}
		}
	}
	bad := append([][2]uint32{}, pairs[:10]...)
	bad = append(bad, [2]uint32{0, uint32(g.NumNodes())})
	if _, err := BatchQuery(func() Router { return NewDijkstra(g) }, bad, 3, Options{}); !errors.Is(err, ErrNodeOutOfRange) {
		t.Errorf("batch with bad pair: err = %v, want ErrNodeOutOfRange", err)
	}
}

func TestPoolConcurrent(t *testing.T) {
	g := testgraphs.Grid(20, 20, 9, 4)
	var created atomic.Int32
	p := NewPool(func() Router { created.Add(1); return NewAStar(g, NewHeuristic(g)) }, 2)
	oracle := NewDijkstra(g)
	pairs := testgraphs.Pairs(400, 200, 8)
	errs := make(chan error, len(pairs))
	for _, pr := range pairs {
		go func() {
			got, err := p.Query(pr[0], pr[1], Options{})
			if err != nil {
				errs <- err
				return
			}
			errs <- nil
			_ = got
		}()
	}
	for range pairs {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if c := created.Load(); c > 2 {
		t.Errorf("pool created %d routers, limit is 2", c)
	}
	for _, pr := range pairs[:20] {
		got, _ := p.Query(pr[0], pr[1], Options{})
		want, _ := oracle.Query(pr[0], pr[1], Options{})
		if got.Distance != want.Distance {
			t.Fatalf("pool query %v: %d, want %d", pr, got.Distance, want.Distance)
		}
	}
}

// ---- heap ----

func TestHeapOrder(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	var h Heap
	var ref []Item
	for round := 0; round < 2000; round++ {
		if rng.Intn(3) != 0 || h.Len() == 0 {
			it := Item{uint64(rng.Intn(50)), uint32(rng.Intn(1000))}
			h.Push(it.Key, it.Node)
			ref = append(ref, it)
			continue
		}
		got := h.Pop()
		bi := 0
		for i := range ref {
			if less(ref[i], ref[bi]) {
				bi = i
			}
		}
		if got != ref[bi] {
			t.Fatalf("round %d: popped %v, want %v", round, got, ref[bi])
		}
		ref = append(ref[:bi], ref[bi+1:]...)
	}
}

// stdHeap is the container/heap version kept only for the benchmark that
// justifies the typed heap.
type stdHeap []Item

func (h stdHeap) Len() int           { return len(h) }
func (h stdHeap) Less(i, j int) bool { return less(h[i], h[j]) }
func (h stdHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *stdHeap) Push(x any)        { *h = append(*h, x.(Item)) }
func (h *stdHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

func heapWorkload() []uint64 {
	rng := rand.New(rand.NewSource(1))
	keys := make([]uint64, 100000)
	for i := range keys {
		keys[i] = uint64(rng.Intn(1 << 30))
	}
	return keys
}

func BenchmarkHeapTyped(b *testing.B) {
	keys := heapWorkload()
	var h Heap
	b.ReportAllocs()
	for b.Loop() {
		h.Reset()
		for i, k := range keys {
			h.Push(k, uint32(i))
			if i%3 == 2 {
				h.Pop()
			}
		}
		for h.Len() > 0 {
			h.Pop()
		}
	}
}

func BenchmarkHeapContainer(b *testing.B) {
	keys := heapWorkload()
	h := &stdHeap{}
	b.ReportAllocs()
	for b.Loop() {
		*h = (*h)[:0]
		for i, k := range keys {
			heap.Push(h, Item{k, uint32(i)})
			if i%3 == 2 {
				heap.Pop(h)
			}
		}
		for h.Len() > 0 {
			heap.Pop(h)
		}
	}
}

// ---- query benchmarks on the committed fixture ----

func benchRouter(b *testing.B, mk func(g *graph.Graph) Router) {
	g, err := testgraphs.Fixture()
	if err != nil {
		b.Fatal(err)
	}
	r := mk(g)
	pairs := testgraphs.Pairs(g.NumNodes(), 1000, 99)
	b.ResetTimer()
	i := 0
	for b.Loop() {
		p := pairs[i%len(pairs)]
		i++
		if _, err := r.Query(p[0], p[1], Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDijkstra(b *testing.B) {
	benchRouter(b, func(g *graph.Graph) Router { return NewDijkstra(g) })
}

func BenchmarkBidirectional(b *testing.B) {
	benchRouter(b, func(g *graph.Graph) Router { return NewBidirectional(g, g.Reverse()) })
}

func BenchmarkAStar(b *testing.B) {
	benchRouter(b, func(g *graph.Graph) Router { return NewAStar(g, NewHeuristic(g)) })
}

// TestHeuristicConsistent checks h(u) <= w(u,v) + h(v) on every edge of the
// real fixture for many targets, and h(target) == 0: the property that makes
// A* with early exit exact.
func TestHeuristicConsistent(t *testing.T) {
	g, err := testgraphs.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	h := NewHeuristic(g)
	rng := rand.New(rand.NewSource(4))
	for k := 0; k < 25; k++ {
		tgt := uint32(rng.Intn(g.NumNodes()))
		if h.estimate(tgt, tgt) != 0 {
			t.Fatalf("h(target) = %d, want 0", h.estimate(tgt, tgt))
		}
		for u := 0; u < g.NumNodes(); u++ {
			hu := h.estimate(uint32(u), tgt)
			for i := g.Offsets[u]; i < g.Offsets[u+1]; i++ {
				v := g.Targets[i]
				if hu > uint64(g.Weights[i])+h.estimate(v, tgt) {
					t.Fatalf("inconsistent: h(%d)=%d > w=%d + h(%d)=%d (target %d)", u, hu, g.Weights[i], v, h.estimate(v, tgt), tgt)
				}
			}
		}
	}
}
