package bench

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ScyBerry297/routing-engine/internal/algo"
	"github.com/ScyBerry297/routing-engine/internal/testgraphs"
)

func TestSummarize(t *testing.T) {
	var ds []time.Duration
	for i := 1; i <= 100; i++ {
		ds = append(ds, time.Duration(i)*time.Microsecond)
	}
	mean, median, p95, p99 := summarize(ds)
	if mean != 50.5 || median != 50 || p95 != 95 || p99 != 99 {
		t.Errorf("summarize(1..100 us) = %v %v %v %v, want 50.5 50 95 99", mean, median, p95, p99)
	}
	if m, _, _, _ := summarize(nil); m != 0 {
		t.Errorf("empty summarize mean = %v", m)
	}
}

func TestQuerySetsAreReproducible(t *testing.T) {
	a, b := RandomQueries(1000, 50, 7), RandomQueries(1000, 50, 7)
	for i := range a.Pairs {
		if a.Pairs[i] != b.Pairs[i] {
			t.Fatal("same seed gave different queries")
		}
	}
	path := filepath.Join(t.TempDir(), "q.json")
	if err := a.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := LoadQueries(path, 1000)
	if err != nil || len(got.Pairs) != 50 || got.Pairs[3] != a.Pairs[3] {
		t.Fatalf("load: %v", err)
	}
	if _, err := LoadQueries(path, 999); err == nil {
		t.Error("LoadQueries accepted a set made for another graph size")
	}
}

func TestRankQueries(t *testing.T) {
	g := testgraphs.Grid(20, 20, 5, 1)
	qs, err := RankQueries(g, 5, 2, 8, 1)
	if err != nil {
		t.Fatal(err)
	}
	d := algo.NewDijkstra(g)
	for i, p := range qs.Pairs {
		order, _ := d.SettleOrder(p[0], -1)
		if order[(1<<qs.Rank[i])-1] != p[1] {
			t.Fatalf("pair %d: target is not the 2^%d-th settled node", i, qs.Rank[i])
		}
	}
	if len(qs.Pairs) != 5*7 {
		t.Errorf("got %d rank queries, want 35 (5 sources x ranks 2..8)", len(qs.Pairs))
	}
}

func TestRunAllDetectsMismatch(t *testing.T) {
	g := testgraphs.Grid(10, 10, 9, 2)
	pairs := RandomQueries(g.NumNodes(), 30, 1).Pairs
	good := []Algorithm{
		{"dijkstra", func() algo.Router { return algo.NewDijkstra(g) }},
		{"bidir", func() algo.Router { return algo.NewBidirectional(g, g.Reverse()) }},
	}
	res, err := RunAll(good, pairs, 5)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].SpeedupVsDijk != 1 || res[1].MeanNodesSettled <= 0 {
		t.Errorf("unexpected results %+v", res)
	}
	md := (&Report{Region: "test", Algorithms: res}).Markdown()
	if !strings.Contains(md, "| bidir |") {
		t.Errorf("markdown missing algorithm row:\n%s", md)
	}
	// A router on a different graph returns different distances.
	other := testgraphs.Grid(10, 10, 9, 3)
	bad := append(good[:1:1], Algorithm{"wrong", func() algo.Router { return algo.NewDijkstra(other) }})
	if _, err := RunAll(bad, pairs, 0); err == nil || !strings.Contains(err.Error(), "MISMATCH") {
		t.Errorf("RunAll with a wrong router: err = %v, want a MISMATCH error", err)
	}
	if _, err := RunAll(good[1:], pairs, 0); err == nil {
		t.Error("RunAll without dijkstra first should fail")
	}
}
