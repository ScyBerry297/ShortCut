// Command bench measures every algorithm on a graph + CH file pair and
// writes bench/results/latest.json plus a Markdown table.
//
//	bench -graph data/region.graph -ch data/region.ch -region "Region name" -n 1000
//
// Every algorithm's distance is checked against Dijkstra for every query;
// the run aborts on the first mismatch. Machine information is detected
// automatically where possible; override it with -cpu and -ram-gb.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ScyBerry297/routing-engine/internal/algo"
	"github.com/ScyBerry297/routing-engine/internal/bench"
	"github.com/ScyBerry297/routing-engine/internal/ch"
	"github.com/ScyBerry297/routing-engine/internal/graph"
	"github.com/ScyBerry297/routing-engine/internal/spatial"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bench:", err)
		os.Exit(1)
	}
}

func heapNow() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

func run() error {
	graphPath := flag.String("graph", "", "graph file (required)")
	chPath := flag.String("ch", "", "CH file (required)")
	region := flag.String("region", "", "region name for the report (required)")
	n := flag.Int("n", 1000, "number of random queries to generate")
	seed := flag.Int64("seed", 1, "query RNG seed")
	kind := flag.String("kind", "random", "query kind: random or rank")
	rankSources := flag.Int("rank-sources", 100, "sources for -kind rank")
	queriesIn := flag.String("queries", "", "load this query set instead of generating one")
	queriesOut := flag.String("save-queries", "", "save the generated query set here")
	algos := flag.String("algos", "dijkstra,bidir,astar,ch", "algorithms (dijkstra must be first)")
	stall := flag.Bool("stall", false, "use stall-on-demand in CH queries")
	warmup := flag.Int("warmup", 50, "untimed warm-up queries per algorithm")
	workers := flag.String("workers", "", "batch scaling worker counts, e.g. 1,2,4,8 (default: powers of 2 up to NumCPU)")
	scalingN := flag.Int("scaling-queries", 20000, "random queries per CH scaling run (Dijkstra uses 200); 0 skips scaling")
	outJSON := flag.String("out-json", "bench/results/latest.json", "JSON output")
	outMD := flag.String("out-md", "bench/results/latest.md", "Markdown output")
	cpu := flag.String("cpu", "", "override detected CPU model")
	ram := flag.Float64("ram-gb", 0, "override detected RAM (GB)")
	flag.Parse()
	if *graphPath == "" || *chPath == "" || *region == "" {
		return fmt.Errorf("-graph, -ch and -region are required")
	}

	base := heapNow()
	g, err := graph.ReadFile(*graphPath)
	if err != nil {
		return err
	}
	heapGraph := heapNow() - base
	h, err := ch.ReadFile(*chPath)
	if err != nil {
		return err
	}
	if err := h.Matches(g.NumNodes(), g.NumEdges()); err != nil {
		return err
	}
	heapCH := heapNow() - base
	fmt.Printf("loaded %d nodes, %d edges, %d shortcuts\n", g.NumNodes(), g.NumEdges(), h.NumShortcuts())

	var qs bench.QuerySet
	switch {
	case *queriesIn != "":
		if qs, err = bench.LoadQueries(*queriesIn, g.NumNodes()); err != nil {
			return err
		}
	case *kind == "random":
		qs = bench.RandomQueries(g.NumNodes(), *n, *seed)
	case *kind == "rank":
		maxExp := 0
		for 1<<(maxExp+1) <= g.NumNodes() {
			maxExp++
		}
		fmt.Printf("generating rank queries (%d sources, ranks 2^4..2^%d)\n", *rankSources, maxExp)
		if qs, err = bench.RankQueries(g, *rankSources, 4, maxExp, *seed); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown -kind %q", *kind)
	}
	if *queriesOut != "" {
		if err := qs.Save(*queriesOut); err != nil {
			return err
		}
	}

	rev := g.Reverse()
	heur := algo.NewHeuristic(g)
	factories := map[string]func() algo.Router{
		"dijkstra": func() algo.Router { return algo.NewDijkstra(g) },
		"bidir":    func() algo.Router { return algo.NewBidirectional(g, rev) },
		"astar":    func() algo.Router { return algo.NewAStar(g, heur) },
		"ch":       func() algo.Router { return ch.NewRouter(h, *stall) },
	}
	var list []bench.Algorithm
	for _, name := range strings.Split(*algos, ",") {
		f, ok := factories[strings.TrimSpace(name)]
		if !ok {
			return fmt.Errorf("unknown algorithm %q", name)
		}
		list = append(list, bench.Algorithm{Name: strings.TrimSpace(name), NewRouter: f})
	}

	fmt.Printf("running %d %s queries x %d algorithms (all checked against Dijkstra)\n", len(qs.Pairs), qs.Kind, len(list))
	results, err := bench.RunAll(list, qs.Pairs, *warmup)
	if err != nil {
		return err
	}

	m := bench.DetectMachine()
	if *cpu != "" {
		m.CPU = *cpu
	}
	if *ram > 0 {
		m.RAMGB = *ram
	}
	rep := &bench.Report{
		Region: *region, Machine: m, Nodes: g.NumNodes(), Edges: g.NumEdges(), Shortcuts: h.NumShortcuts(),
		QueryKind: qs.Kind, QueryCount: len(qs.Pairs), Seed: qs.Seed, StallOnDemand: *stall,
		Memory: bench.Memory{
			GraphArrays:    int64(4*len(g.Offsets) + 8*len(g.Targets) + 16*len(g.Lat)),
			CHArrays:       h.SizeBytes(),
			HeapAfterGraph: heapGraph, HeapAfterCH: heapCH,
		},
		Algorithms: results,
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
	}
	if qs.Kind == "rank" {
		rep.ByRank = bench.ByRank(results, qs.Rank)
	}
	if meta, err := readMeta(*chPath + ".json"); err == nil {
		rep.Preprocess = meta
	}

	// Batch scaling.
	counts := powersOfTwo(runtime.NumCPU())
	if *workers != "" {
		counts = nil
		for _, s := range strings.Split(*workers, ",") {
			w, err := strconv.Atoi(strings.TrimSpace(s))
			if err != nil || w < 1 {
				return fmt.Errorf("bad -workers entry %q", s)
			}
			counts = append(counts, w)
		}
	}
	// A separate, larger random set: CH queries take microseconds, so a
	// short batch would mostly measure per-worker workspace allocation.
	scalingPairs := bench.RandomQueries(g.NumNodes(), max(*scalingN, 200), *seed+1).Pairs
	for _, name := range []string{"ch", "dijkstra"} {
		f, ok := factories[name]
		if !ok || *scalingN <= 0 {
			continue
		}
		pairs := scalingPairs[:*scalingN]
		if name == "dijkstra" {
			pairs = scalingPairs[:200]
		}
		fmt.Printf("batch scaling: %s, %d queries, workers %v\n", name, len(pairs), counts)
		rows, err := bench.Scaling(bench.Algorithm{Name: name, NewRouter: f}, pairs, counts, 3)
		if err != nil {
			return err
		}
		rep.Scaling = append(rep.Scaling, rows...)
	}

	// Snapping.
	t0 := time.Now()
	ix := spatial.New(g.Lat, g.Lon)
	build := time.Since(t0)
	minLat, minLon, maxLat, maxLon := ix.Bounds()
	rng := rand.New(rand.NewSource(*seed))
	pts := make([][2]float64, 2000)
	for i := range pts {
		pts[i] = [2]float64{minLat + rng.Float64()*(maxLat-minLat), minLon + rng.Float64()*(maxLon-minLon)}
	}
	t0 = time.Now()
	for _, p := range pts {
		ix.Nearest(p[0], p[1])
	}
	gridUs := float64(time.Since(t0).Nanoseconds()) / 1e3 / float64(len(pts))
	bruteN := 200
	t0 = time.Now()
	for _, p := range pts[:bruteN] {
		spatial.BruteForce(g.Lat, g.Lon, p[0], p[1])
	}
	bruteUs := float64(time.Since(t0).Nanoseconds()) / 1e3 / float64(bruteN)
	rep.Snapping = &bench.Snapping{Queries: len(pts), GridMicros: gridUs, BruteMicros: bruteUs, BuildMillis: float64(build.Microseconds()) / 1e3}

	md := rep.Markdown()
	fmt.Println()
	fmt.Print(md)
	for _, p := range []string{*outJSON, *outMD} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*outJSON, append(data, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(*outMD, []byte(md), 0o644); err != nil {
		return err
	}
	fmt.Printf("\nwrote %s and %s\n", *outJSON, *outMD)
	return nil
}

func powersOfTwo(maxW int) []int {
	var out []int
	for w := 1; w <= maxW; w *= 2 {
		out = append(out, w)
	}
	if out[len(out)-1] != maxW {
		out = append(out, maxW)
	}
	return out
}

func readMeta(path string) (*bench.Preprocess, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m struct {
		Seconds float64 `json:"preprocess_seconds"`
		Limit   int     `json:"witness_settle_limit"`
		ED      int64   `json:"priority_edge_diff"`
		CN      int64   `json:"priority_contracted_neighbors"`
		Level   int64   `json:"priority_level"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &bench.Preprocess{Seconds: m.Seconds, WitnessSettleLimit: m.Limit,
		Priority: fmt.Sprintf("%d*ED + %d*CN + %d*level", m.ED, m.CN, m.Level)}, nil
}
