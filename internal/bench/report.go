package bench

import (
	"fmt"
	"strings"
)

// Report is everything one cmd/bench run measured. It is written as
// bench/results/latest.json and rendered as Markdown.
type Report struct {
	Region        string       `json:"region"`
	Machine       Machine      `json:"machine"`
	Nodes         int          `json:"nodes"`
	Edges         int          `json:"edges"`
	Shortcuts     int          `json:"shortcuts"`
	QueryKind     string       `json:"query_kind"`
	QueryCount    int          `json:"query_count"`
	Seed          int64        `json:"seed"`
	StallOnDemand bool         `json:"ch_stall_on_demand"`
	Preprocess    *Preprocess  `json:"preprocess,omitempty"`
	Memory        Memory       `json:"memory"`
	Algorithms    []AlgoResult `json:"algorithms"`
	ByRank        []RankRow    `json:"by_rank,omitempty"`
	Scaling       []ScalingRow `json:"batch_scaling,omitempty"`
	Snapping      *Snapping    `json:"snapping,omitempty"`
	Timestamp     string       `json:"timestamp"`
}

// Preprocess holds the CH preprocessing figures (from the .ch.json sidecar
// written by cmd/preprocess).
type Preprocess struct {
	Seconds            float64 `json:"seconds"`
	WitnessSettleLimit int     `json:"witness_settle_limit"`
	Priority           string  `json:"priority"`
}

// Memory reports sizes in bytes. *Arrays are exact sizes of the data arrays;
// HeapAfter* are Go heap measurements after a GC.
type Memory struct {
	GraphArrays    int64 `json:"graph_arrays_bytes"`
	CHArrays       int64 `json:"ch_arrays_bytes"`
	HeapAfterGraph int64 `json:"heap_after_graph_bytes"`
	HeapAfterCH    int64 `json:"heap_after_graph_and_ch_bytes"`
}

// Snapping compares the grid index with brute force.
type Snapping struct {
	Queries     int     `json:"queries"`
	GridMicros  float64 `json:"grid_mean_us"`
	BruteMicros float64 `json:"brute_force_mean_us"`
	BuildMillis float64 `json:"grid_build_ms"`
}

func mb(b int64) string { return fmt.Sprintf("%.1f MB", float64(b)/1e6) }

// Markdown renders the report as GitHub-flavoured Markdown.
func (r *Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "### Benchmark: %s\n\n", r.Region)
	fmt.Fprintf(&b, "- Machine: %s, %d logical cores, %.1f GB RAM, %s, %s\n", r.Machine.CPU, r.Machine.Cores, r.Machine.RAMGB, r.Machine.OS, r.Machine.GoVersion)
	fmt.Fprintf(&b, "- Graph: %d nodes, %d edges; CH adds %d shortcuts (%.2f per edge)\n", r.Nodes, r.Edges, r.Shortcuts, float64(r.Shortcuts)/float64(max(1, r.Edges)))
	fmt.Fprintf(&b, "- Queries: %d %s pairs, seed %d; CH stall-on-demand: %v\n", r.QueryCount, r.QueryKind, r.Seed, r.StallOnDemand)
	if p := r.Preprocess; p != nil {
		fmt.Fprintf(&b, "- CH preprocessing: %.2f s (witness limit %d, priority %s)\n", p.Seconds, p.WitnessSettleLimit, p.Priority)
	}
	fmt.Fprintf(&b, "- Memory: graph arrays %s, CH arrays %s; Go heap %s (graph) / %s (graph + CH)\n",
		mb(r.Memory.GraphArrays), mb(r.Memory.CHArrays), mb(r.Memory.HeapAfterGraph), mb(r.Memory.HeapAfterCH))
	fmt.Fprintf(&b, "- Run at %s\n\n", r.Timestamp)

	b.WriteString("| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, a := range r.Algorithms {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %.0f | %.0f | %.1fx | %.1fx |\n", a.Name,
			us(a.MeanMicros), us(a.MedianMicros), us(a.P95Micros), us(a.P99Micros),
			a.MeanNodesSettled, a.MeanEdgesRelaxed, a.SpeedupVsDijk, a.SettledVsDijk)
	}
	b.WriteString("\n**Search space** (nodes settled per query)\n\n| Algorithm | Median | p95 | Max |\n|---|---:|---:|---:|\n")
	for _, a := range r.Algorithms {
		fmt.Fprintf(&b, "| %s | %d | %d | %d |\n", a.Name, a.MedianSettled, a.P95Settled, a.MaxSettled)
	}
	if len(r.ByRank) > 0 {
		b.WriteString("\n**By Dijkstra rank** (target = 2^r-th node settled from the source; medians)\n\n")
		b.WriteString("| r | Queries | Dijkstra | CH | Speed-up | Dijkstra settled | CH settled |\n|---:|---:|---:|---:|---:|---:|---:|\n")
		for _, row := range r.ByRank {
			fmt.Fprintf(&b, "| %d | %d | %s | %s | %.1fx | %.0f | %.0f |\n", row.Rank, row.Queries,
				us(row.DijkstraUs), us(row.CHUs), row.DijkstraUs/max(row.CHUs, 1e-9), row.DijkstraNodes, row.CHNodes)
		}
	}
	if len(r.Scaling) > 0 {
		b.WriteString("\n**Batch query scaling** (best of 3)\n\n| Algorithm | Workers | Queries/s | Speed-up |\n|---|---:|---:|---:|\n")
		for _, s := range r.Scaling {
			fmt.Fprintf(&b, "| %s | %d | %.0f | %.2fx |\n", s.Algorithm, s.Workers, s.QueriesPerSec, s.Speedup)
		}
	}
	if s := r.Snapping; s != nil {
		fmt.Fprintf(&b, "\n**Snapping** (%d random points in the bounding box): grid %s, brute force %s (%.0fx); grid build %.1f ms\n",
			s.Queries, us(s.GridMicros), us(s.BruteMicros), s.BruteMicros/max(s.GridMicros, 1e-9), s.BuildMillis)
	}
	return b.String()
}

// us formats microseconds with a sensible unit.
func us(v float64) string {
	switch {
	case v >= 1e6:
		return fmt.Sprintf("%.2f s", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.2f ms", v/1e3)
	default:
		return fmt.Sprintf("%.1f µs", v)
	}
}
