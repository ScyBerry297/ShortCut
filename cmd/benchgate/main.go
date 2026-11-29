// Command benchgate is the CI performance regression gate.
//
// It builds the road graph and CH from the committed fixture extract
// (testdata/andorra.osm.pbf), runs a fixed, seeded query set with every
// algorithm, and compares the work counters with bench/baseline.json:
//
//   - mean NodesSettled and mean EdgesRelaxed (per algorithm) and the CH
//     shortcut count must not grow by more than -tolerance (default 5%).
//     These counters are deterministic, so any change is caused by code,
//     not by the CI machine.
//   - mean query time is compared with a generous -time-tolerance (default
//     50%) and only produces warnings, because shared CI runners are noisy.
//
// Run with -update-baseline to accept new numbers intentionally (for
// example after an optimisation). Every distance is also checked against
// Dijkstra, so the gate fails on wrong answers too.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/ScyBerry297/routing-engine/internal/algo"
	"github.com/ScyBerry297/routing-engine/internal/bench"
	"github.com/ScyBerry297/routing-engine/internal/ch"
	"github.com/ScyBerry297/routing-engine/internal/osm"
)

// Baseline is the committed reference.
type Baseline struct {
	Fixture    string                `json:"fixture"`
	Nodes      int                   `json:"nodes"`
	Edges      int                   `json:"edges"`
	Shortcuts  int                   `json:"shortcuts"`
	Seed       int64                 `json:"seed"`
	Queries    int                   `json:"queries"`
	Algorithms map[string]AlgoMetric `json:"algorithms"`
}

// AlgoMetric holds the gated numbers of one algorithm.
type AlgoMetric struct {
	MeanNodesSettled float64 `json:"mean_nodes_settled"`
	MeanEdgesRelaxed float64 `json:"mean_edges_relaxed"`
	MeanMicros       float64 `json:"mean_us"`
}

func main() {
	code, err := run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "benchgate:", err)
		os.Exit(2)
	}
	os.Exit(code)
}

func run() (int, error) {
	fixture := flag.String("fixture", "testdata/andorra.osm.pbf", "fixture PBF")
	baselinePath := flag.String("baseline", "bench/baseline.json", "baseline file")
	queries := flag.Int("queries", 500, "number of random queries")
	seed := flag.Int64("seed", 1, "query seed")
	tol := flag.Float64("tolerance", 0.05, "allowed relative increase of work counters")
	timeTol := flag.Float64("time-tolerance", 0.50, "relative time increase that triggers a warning")
	update := flag.Bool("update-baseline", false, "write the measured numbers as the new baseline")
	flag.Parse()

	g, _, err := osm.FromFile(*fixture, 0)
	if err != nil {
		return 0, err
	}
	h, _, err := ch.Build(g, ch.DefaultParams())
	if err != nil {
		return 0, err
	}
	rev := g.Reverse()
	heur := algo.NewHeuristic(g)
	algos := []bench.Algorithm{
		{Name: "dijkstra", NewRouter: func() algo.Router { return algo.NewDijkstra(g) }},
		{Name: "bidir", NewRouter: func() algo.Router { return algo.NewBidirectional(g, rev) }},
		{Name: "astar", NewRouter: func() algo.Router { return algo.NewAStar(g, heur) }},
		{Name: "ch", NewRouter: func() algo.Router { return ch.NewRouter(h, false) }},
		{Name: "ch-stall", NewRouter: func() algo.Router { return ch.NewRouter(h, true) }},
	}
	qs := bench.RandomQueries(g.NumNodes(), *queries, *seed)
	results, err := bench.RunAll(algos, qs.Pairs, 20)
	if err != nil {
		return 1, err // includes distance mismatches
	}
	cur := Baseline{Fixture: *fixture, Nodes: g.NumNodes(), Edges: g.NumEdges(), Shortcuts: h.NumShortcuts(),
		Seed: *seed, Queries: *queries, Algorithms: map[string]AlgoMetric{}}
	for _, r := range results {
		cur.Algorithms[r.Name] = AlgoMetric{MeanNodesSettled: r.MeanNodesSettled, MeanEdgesRelaxed: r.MeanEdgesRelaxed, MeanMicros: r.MeanMicros}
	}

	if *update {
		data, err := json.MarshalIndent(cur, "", "  ")
		if err != nil {
			return 0, err
		}
		if err := os.WriteFile(*baselinePath, append(data, '\n'), 0o644); err != nil {
			return 0, err
		}
		fmt.Printf("wrote baseline %s\n", *baselinePath)
		return 0, nil
	}

	data, err := os.ReadFile(*baselinePath)
	if err != nil {
		return 0, fmt.Errorf("reading baseline (create it with -update-baseline): %w", err)
	}
	var base Baseline
	if err := json.Unmarshal(data, &base); err != nil {
		return 0, err
	}
	if base.Seed != cur.Seed || base.Queries != cur.Queries {
		return 0, fmt.Errorf("baseline used seed %d / %d queries, this run %d / %d", base.Seed, base.Queries, cur.Seed, cur.Queries)
	}

	failed := false
	check := func(name string, got, want float64, tolerance float64, gate bool) {
		status := "ok"
		if want > 0 && got > want*(1+tolerance) {
			if gate {
				status, failed = "FAIL", true
			} else {
				status = "warn"
			}
		} else if want > 0 && got < want*(1-tolerance) {
			status = "better (consider -update-baseline)"
		}
		change := 0.0
		if want > 0 {
			change = 100 * (got - want) / want
		}
		fmt.Printf("%-34s %14.1f %14.1f %+8.1f%%  %s\n", name, want, got, change, status)
	}
	fmt.Printf("fixture %s: %d nodes, %d edges; %d queries, seed %d\n\n", *fixture, cur.Nodes, cur.Edges, cur.Queries, cur.Seed)
	fmt.Printf("%-34s %14s %14s %9s\n", "metric", "baseline", "current", "change")
	if base.Nodes != cur.Nodes || base.Edges != cur.Edges {
		fmt.Printf("graph changed: baseline %d/%d nodes/edges, now %d/%d (parser change?)\n", base.Nodes, base.Edges, cur.Nodes, cur.Edges)
		failed = true
	}
	check("ch shortcuts", float64(cur.Shortcuts), float64(base.Shortcuts), *tol, true)
	names := make([]string, 0, len(base.Algorithms))
	for n := range base.Algorithms {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		b := base.Algorithms[n]
		c, ok := cur.Algorithms[n]
		if !ok {
			fmt.Printf("%s: missing from current run\n", n)
			failed = true
			continue
		}
		check(n+" mean nodes settled", c.MeanNodesSettled, b.MeanNodesSettled, *tol, true)
		check(n+" mean edges relaxed", c.MeanEdgesRelaxed, b.MeanEdgesRelaxed, *tol, true)
		check(n+" mean time (us, warn only)", c.MeanMicros, b.MeanMicros, *timeTol, false)
	}
	if failed {
		fmt.Println("\nbenchgate: FAILED (work counters regressed beyond tolerance)")
		return 1, nil
	}
	fmt.Println("\nbenchgate: passed")
	return 0, nil
}
