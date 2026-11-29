// Command preprocess builds the routing files for a region:
//
//	preprocess -in region.osm.pbf -out-graph region.graph -out-ch region.ch
//
// It parses the PBF into the drivable road graph (largest strongly connected
// component only), writes it, then runs Contraction Hierarchies
// preprocessing and writes the hierarchy plus a small JSON sidecar
// (region.ch.json) with the preprocessing statistics that cmd/bench reports.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/ScyBerry297/routing-engine/internal/ch"
	"github.com/ScyBerry297/routing-engine/internal/graph"
	"github.com/ScyBerry297/routing-engine/internal/osm"
)

// Meta is the content of the .ch.json sidecar.
type Meta struct {
	Source             string    `json:"source"`
	Nodes              int       `json:"nodes"`
	Edges              int       `json:"edges"`
	Shortcuts          int       `json:"shortcuts"`
	PreprocessSeconds  float64   `json:"preprocess_seconds"`
	WitnessSettleLimit int       `json:"witness_settle_limit"`
	PriorityEdgeDiff   int64     `json:"priority_edge_diff"`
	PriorityCN         int64     `json:"priority_contracted_neighbors"`
	PriorityLevel      int64     `json:"priority_level"`
	RecomputeNeighbors bool      `json:"recompute_neighbors"`
	WitnessSearches    int       `json:"witness_searches"`
	WitnessLimitHits   int       `json:"witness_limit_hits"`
	GraphBytes         int64     `json:"graph_bytes"`
	CHBytes            int64     `json:"ch_bytes"`
	CreatedAt          time.Time `json:"created_at"`
	GoVersion          string    `json:"go_version"`
	NumCPU             int       `json:"num_cpu"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "preprocess:", err)
		os.Exit(1)
	}
}

func run() error {
	in := flag.String("in", "", "input .osm.pbf file (or an existing .graph file with -from-graph)")
	fromGraph := flag.Bool("from-graph", false, "treat -in as an already built .graph file and only run CH")
	outGraph := flag.String("out-graph", "", "output graph file (required unless -from-graph)")
	outCH := flag.String("out-ch", "", "output CH file (required unless -skip-ch)")
	skipCH := flag.Bool("skip-ch", false, "only build the graph")
	workers := flag.Int("workers", 0, "PBF decode goroutines (0 = all CPUs)")
	def := ch.DefaultParams()
	limit := flag.Int("witness-limit", def.WitnessSettleLimit, "witness search settle limit (<=0: unlimited)")
	ed := flag.Int64("prio-ed", def.EdgeDiff, "priority coefficient for edge difference")
	cn := flag.Int64("prio-cn", def.ContractedNeighbors, "priority coefficient for contracted neighbours")
	lvl := flag.Int64("prio-level", def.Level, "priority coefficient for level")
	recompute := flag.Bool("recompute-neighbors", def.RecomputeNeighbors, "recompute neighbour priorities after each contraction")
	verify := flag.Bool("verify", false, "run the full shortcut verification after CH (slow on large graphs)")
	flag.Parse()

	if *in == "" {
		return fmt.Errorf("-in is required")
	}
	if !*fromGraph && *outGraph == "" {
		return fmt.Errorf("-out-graph is required")
	}
	if !*skipCH && *outCH == "" {
		return fmt.Errorf("-out-ch is required (or pass -skip-ch)")
	}

	var g *graph.Graph
	if *fromGraph {
		var err error
		if g, err = graph.ReadFile(*in); err != nil {
			return fmt.Errorf("reading graph: %w", err)
		}
		fmt.Printf("loaded graph %s: %d nodes, %d edges\n", *in, g.NumNodes(), g.NumEdges())
	} else {
		fmt.Printf("parsing %s\n", *in)
		var st osm.Stats
		var err error
		g, st, err = osm.FromFile(*in, *workers)
		if err != nil {
			return err
		}
		fmt.Printf("  ways:  %d seen, %d drivable            (pass 1: %v)\n", st.WaysSeen, st.WaysKept, st.WaysPass.Round(time.Millisecond))
		fmt.Printf("  nodes: %d referenced, %d missing        (pass 2: %v)\n", st.NodesReferenced, st.NodesMissing, st.NodesPass.Round(time.Millisecond))
		fmt.Printf("  edges: %d directed (deduplicated)\n", st.EdgesBuilt)
		fmt.Printf("  SCC:   %d components; largest kept: %d nodes, %d edges (%v)\n", st.Components, st.Nodes, st.Edges, st.BuildTime.Round(time.Millisecond))
		if err := g.WriteFile(*outGraph); err != nil {
			return fmt.Errorf("writing graph: %w", err)
		}
		fmt.Printf("wrote %s (%s)\n", *outGraph, fileSize(*outGraph))
	}
	if *skipCH {
		return nil
	}

	p := ch.Params{WitnessSettleLimit: *limit, EdgeDiff: *ed, ContractedNeighbors: *cn, Level: *lvl, RecomputeNeighbors: *recompute}
	fmt.Printf("contracting (witness limit %d, priority %d*ED + %d*CN + %d*level, recompute neighbours %v)\n",
		p.WitnessSettleLimit, p.EdgeDiff, p.ContractedNeighbors, p.Level, p.RecomputeNeighbors)
	h, st, err := ch.Build(g, p)
	if err != nil {
		return err
	}
	fmt.Printf("  %d shortcuts (%.2f per original edge) in %v\n", st.Shortcuts, float64(st.Shortcuts)/float64(max(1, g.NumEdges())), st.Duration.Round(time.Millisecond))
	fmt.Printf("  %d witness searches, %d hit the settle limit\n", st.WitnessSearches, st.WitnessLimitHits)
	if *verify {
		if err := h.Verify(); err != nil {
			return fmt.Errorf("verification failed: %w", err)
		}
		fmt.Println("  verification passed")
	}
	if err := h.WriteFile(*outCH); err != nil {
		return fmt.Errorf("writing CH: %w", err)
	}
	fmt.Printf("wrote %s (%s)\n", *outCH, fileSize(*outCH))

	graphBytes := int64(4*len(g.Offsets) + 8*len(g.Targets) + 16*len(g.Lat))
	meta := Meta{
		Source: *in, Nodes: g.NumNodes(), Edges: g.NumEdges(), Shortcuts: st.Shortcuts,
		PreprocessSeconds: st.Duration.Seconds(), WitnessSettleLimit: p.WitnessSettleLimit,
		PriorityEdgeDiff: p.EdgeDiff, PriorityCN: p.ContractedNeighbors, PriorityLevel: p.Level,
		RecomputeNeighbors: p.RecomputeNeighbors, WitnessSearches: st.WitnessSearches, WitnessLimitHits: st.WitnessLimitHits,
		GraphBytes: graphBytes, CHBytes: h.SizeBytes(),
		CreatedAt: time.Now().UTC(), GoVersion: runtime.Version(), NumCPU: runtime.NumCPU(),
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*outCH+".json", append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("writing sidecar: %w", err)
	}
	fmt.Printf("wrote %s\n", *outCH+".json")
	return nil
}

func fileSize(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return "?"
	}
	return fmt.Sprintf("%.1f MB", float64(fi.Size())/1e6)
}
