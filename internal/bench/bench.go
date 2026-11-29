// Package bench is the benchmark harness behind cmd/bench and cmd/benchgate:
// reproducible query sets, timed runs of every algorithm with a correctness
// check against Dijkstra, batch scaling, snapping timings, machine
// information, and JSON/Markdown reporting.
package bench

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"time"

	"github.com/ScyBerry297/routing-engine/internal/algo"
	"github.com/ScyBerry297/routing-engine/internal/graph"
)

// QuerySet is a reproducible list of queries. Rank is set for Dijkstra-rank
// queries: pair i's target is the 2^Rank[i]-th node settled by Dijkstra from
// its source.
type QuerySet struct {
	Kind  string      `json:"kind"` // "random" or "rank"
	Seed  int64       `json:"seed"`
	Nodes int         `json:"nodes"` // node count of the graph the set was made for
	Pairs [][2]uint32 `json:"pairs"`
	Rank  []int       `json:"rank,omitempty"`
}

// RandomQueries draws count uniform random (src, dst) pairs. On a strongly
// connected graph every pair has a route.
func RandomQueries(n, count int, seed int64) QuerySet {
	rng := rand.New(rand.NewSource(seed))
	qs := QuerySet{Kind: "random", Seed: seed, Nodes: n, Pairs: make([][2]uint32, count)}
	for i := range qs.Pairs {
		qs.Pairs[i] = [2]uint32{uint32(rng.Intn(n)), uint32(rng.Intn(n))}
	}
	return qs
}

// RankQueries builds Dijkstra-rank queries (the standard way to show how
// speed-up grows with query distance): for each of sources random sources,
// run Dijkstra and, for i = minExp..maxExp, pair the source with the
// 2^i-th settled node, if the graph has that many reachable nodes.
func RankQueries(g *graph.Graph, sources, minExp, maxExp int, seed int64) (QuerySet, error) {
	rng := rand.New(rand.NewSource(seed))
	qs := QuerySet{Kind: "rank", Seed: seed, Nodes: g.NumNodes()}
	d := algo.NewDijkstra(g)
	for s := 0; s < sources; s++ {
		src := uint32(rng.Intn(g.NumNodes()))
		order, err := d.SettleOrder(src, 1<<maxExp)
		if err != nil {
			return qs, err
		}
		for i := minExp; i <= maxExp; i++ {
			if 1<<i <= len(order) {
				qs.Pairs = append(qs.Pairs, [2]uint32{src, order[(1<<i)-1]})
				qs.Rank = append(qs.Rank, i)
			}
		}
	}
	return qs, nil
}

// Save writes the query set as JSON.
func (q QuerySet) Save(path string) error {
	data, err := json.Marshal(q)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// LoadQueries reads a query set and checks it fits a graph with n nodes.
func LoadQueries(path string, n int) (QuerySet, error) {
	var q QuerySet
	data, err := os.ReadFile(path)
	if err != nil {
		return q, err
	}
	if err := json.Unmarshal(data, &q); err != nil {
		return q, fmt.Errorf("bench: parsing %s: %w", path, err)
	}
	if q.Nodes != n {
		return q, fmt.Errorf("bench: query set was made for %d nodes, graph has %d", q.Nodes, n)
	}
	return q, nil
}

// Algorithm names a router factory.
type Algorithm struct {
	Name      string
	NewRouter func() algo.Router
}

// AlgoResult aggregates one algorithm's run over a query set.
type AlgoResult struct {
	Name             string  `json:"name"`
	Queries          int     `json:"queries"`
	MeanMicros       float64 `json:"mean_us"`
	MedianMicros     float64 `json:"median_us"`
	P95Micros        float64 `json:"p95_us"`
	P99Micros        float64 `json:"p99_us"`
	MeanNodesSettled float64 `json:"mean_nodes_settled"`
	MeanEdgesRelaxed float64 `json:"mean_edges_relaxed"`
	MedianSettled    int     `json:"median_nodes_settled"`
	P95Settled       int     `json:"p95_nodes_settled"`
	MaxSettled       int     `json:"max_nodes_settled"`
	SpeedupVsDijk    float64 `json:"speedup_vs_dijkstra"` // mean time ratio
	SettledVsDijk    float64 `json:"settled_ratio_vs_dijkstra"`

	durations []time.Duration
	settled   []int
}

// RunAll measures every algorithm on the query set. The first algorithm must
// be Dijkstra: its distances are the reference, and the run aborts with an
// error on the first mismatch from any other algorithm. Each algorithm gets
// a fresh router and warmup untimed queries first.
func RunAll(algos []Algorithm, pairs [][2]uint32, warmup int) ([]AlgoResult, error) {
	if len(algos) == 0 || algos[0].Name != "dijkstra" {
		return nil, fmt.Errorf("bench: the first algorithm must be dijkstra (the oracle)")
	}
	var ref []uint64
	var refFound []bool
	var out []AlgoResult
	for ai, a := range algos {
		r := a.NewRouter()
		for i := 0; i < warmup && i < len(pairs); i++ {
			if _, err := r.Query(pairs[i][0], pairs[i][1], algo.Options{}); err != nil {
				return nil, err
			}
		}
		res := AlgoResult{Name: a.Name, Queries: len(pairs)}
		var sumSettled, sumRelaxed float64
		for i, p := range pairs {
			t0 := time.Now()
			q, err := r.Query(p[0], p[1], algo.Options{})
			el := time.Since(t0)
			if err != nil {
				return nil, fmt.Errorf("bench: %s query %d: %w", a.Name, i, err)
			}
			if ai == 0 {
				ref = append(ref, q.Distance)
				refFound = append(refFound, q.Found)
			} else if q.Distance != ref[i] || q.Found != refFound[i] {
				return nil, fmt.Errorf("bench: MISMATCH %s query %d (%d->%d): distance %d found %v, Dijkstra says %d found %v",
					a.Name, i, p[0], p[1], q.Distance, q.Found, ref[i], refFound[i])
			}
			res.durations = append(res.durations, el)
			res.settled = append(res.settled, q.Stats.NodesSettled)
			sumSettled += float64(q.Stats.NodesSettled)
			sumRelaxed += float64(q.Stats.EdgesRelaxed)
		}
		n := float64(max(1, len(pairs)))
		res.MeanNodesSettled = sumSettled / n
		res.MeanEdgesRelaxed = sumRelaxed / n
		res.MeanMicros, res.MedianMicros, res.P95Micros, res.P99Micros = summarize(res.durations)
		if len(res.settled) > 0 {
			s := slices.Clone(res.settled)
			slices.Sort(s)
			res.MedianSettled = s[(len(s)-1)/2]
			res.P95Settled = s[min(len(s)-1, int(0.95*float64(len(s))))]
			res.MaxSettled = s[len(s)-1]
		}
		out = append(out, res)
	}
	for i := range out {
		if out[i].MeanMicros > 0 {
			out[i].SpeedupVsDijk = out[0].MeanMicros / out[i].MeanMicros
		}
		if out[i].MeanNodesSettled > 0 {
			out[i].SettledVsDijk = out[0].MeanNodesSettled / out[i].MeanNodesSettled
		}
	}
	return out, nil
}

// summarize returns mean, median, p95 and p99 in microseconds.
// Percentiles use the nearest-rank method.
func summarize(ds []time.Duration) (mean, median, p95, p99 float64) {
	if len(ds) == 0 {
		return
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	var sum time.Duration
	for _, d := range s {
		sum += d
	}
	us := func(d time.Duration) float64 { return float64(d.Nanoseconds()) / 1e3 }
	pct := func(p float64) float64 {
		k := int(p*float64(len(s))+0.999999) - 1
		return us(s[min(max(k, 0), len(s)-1)])
	}
	return us(sum) / float64(len(s)), pct(0.5), pct(0.95), pct(0.99)
}

// RankRow summarises one Dijkstra rank for the rank-query table.
type RankRow struct {
	Rank          int     `json:"rank"`
	Queries       int     `json:"queries"`
	DijkstraUs    float64 `json:"dijkstra_median_us"`
	CHUs          float64 `json:"ch_median_us"`
	DijkstraNodes float64 `json:"dijkstra_mean_settled"`
	CHNodes       float64 `json:"ch_mean_settled"`
}

// ByRank groups per-query timings of the "dijkstra" and "ch" results by rank.
func ByRank(results []AlgoResult, ranks []int) []RankRow {
	var dj, ch *AlgoResult
	for i := range results {
		switch results[i].Name {
		case "dijkstra":
			dj = &results[i]
		case "ch":
			ch = &results[i]
		}
	}
	if dj == nil || ch == nil {
		return nil
	}
	groups := map[int][]int{}
	var keys []int
	for i, r := range ranks {
		if _, ok := groups[r]; !ok {
			keys = append(keys, r)
		}
		groups[r] = append(groups[r], i)
	}
	slices.Sort(keys)
	var rows []RankRow
	for _, k := range keys {
		idx := groups[k]
		row := RankRow{Rank: k, Queries: len(idx)}
		var dd, cd []time.Duration
		for _, i := range idx {
			dd = append(dd, dj.durations[i])
			cd = append(cd, ch.durations[i])
			row.DijkstraNodes += float64(dj.settled[i])
			row.CHNodes += float64(ch.settled[i])
		}
		_, row.DijkstraUs, _, _ = summarize(dd)
		_, row.CHUs, _, _ = summarize(cd)
		row.DijkstraNodes /= float64(len(idx))
		row.CHNodes /= float64(len(idx))
		rows = append(rows, row)
	}
	return rows
}

// ScalingRow is one batch-query measurement.
type ScalingRow struct {
	Algorithm     string  `json:"algorithm"`
	Workers       int     `json:"workers"`
	Queries       int     `json:"queries"`
	Seconds       float64 `json:"seconds"`
	QueriesPerSec float64 `json:"queries_per_sec"`
	Speedup       float64 `json:"speedup_vs_1_worker"`
}

// Scaling runs BatchQuery with each worker count (best of reps runs).
func Scaling(a Algorithm, pairs [][2]uint32, workerCounts []int, reps int) ([]ScalingRow, error) {
	var rows []ScalingRow
	for _, w := range workerCounts {
		best := time.Duration(1<<63 - 1)
		for r := 0; r < max(1, reps); r++ {
			t0 := time.Now()
			if _, err := algo.BatchQuery(a.NewRouter, pairs, w, algo.Options{}); err != nil {
				return nil, err
			}
			best = min(best, time.Since(t0))
		}
		rows = append(rows, ScalingRow{Algorithm: a.Name, Workers: w, Queries: len(pairs),
			Seconds: best.Seconds(), QueriesPerSec: float64(len(pairs)) / best.Seconds()})
	}
	for i := range rows {
		rows[i].Speedup = rows[i].QueriesPerSec / rows[0].QueriesPerSec
	}
	return rows, nil
}
