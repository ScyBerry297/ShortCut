// Package graph implements a directed, weighted road graph in compressed
// sparse row (CSR) form.
//
// For node u, its outgoing edges occupy the index range
// [Offsets[u], Offsets[u+1]) in Targets and Weights. Keeping all edges in
// three contiguous arrays is cache-friendly and is how production routing
// engines store graphs.
package graph

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

// Edge is a directed edge used while building a graph.
// Weight is travel time in milliseconds.
type Edge struct {
	From   uint32
	To     uint32
	Weight uint32
}

// Graph is an immutable CSR graph. Node IDs are 0..NumNodes-1.
type Graph struct {
	Offsets []uint32  // length NumNodes+1
	Targets []uint32  // length NumEdges
	Weights []uint32  // length NumEdges, milliseconds
	Lat     []float64 // length NumNodes, degrees
	Lon     []float64 // length NumNodes, degrees
}

// NumNodes returns the number of nodes.
func (g *Graph) NumNodes() int { return len(g.Lat) }

// NumEdges returns the number of directed edges.
func (g *Graph) NumEdges() int { return len(g.Targets) }

// Neighbors returns the outgoing edge targets and weights of node u.
// The returned slices alias the graph's storage and must not be modified.
func (g *Graph) Neighbors(u uint32) (targets, weights []uint32) {
	s, e := g.Offsets[u], g.Offsets[u+1]
	return g.Targets[s:e], g.Weights[s:e]
}

// Build constructs a CSR graph from node coordinates and an edge list.
// Node i has coordinates (lat[i], lon[i]). Edge order within a node follows
// the input order.
func Build(lat, lon []float64, edges []Edge) (*Graph, error) {
	n := len(lat)
	if len(lon) != n {
		return nil, fmt.Errorf("graph: lat has %d entries but lon has %d", n, len(lon))
	}

	offsets := make([]uint32, n+1)
	for _, e := range edges {
		if int(e.From) >= n || int(e.To) >= n {
			return nil, fmt.Errorf("graph: edge %d->%d out of range for %d nodes", e.From, e.To, n)
		}
		offsets[e.From+1]++
	}
	for i := 0; i < n; i++ {
		offsets[i+1] += offsets[i]
	}

	targets := make([]uint32, len(edges))
	weights := make([]uint32, len(edges))
	pos := make([]uint32, n)
	copy(pos, offsets[:n])
	for _, e := range edges {
		p := pos[e.From]
		targets[p] = e.To
		weights[p] = e.Weight
		pos[e.From]++
	}

	g := &Graph{Offsets: offsets, Targets: targets, Weights: weights, Lat: lat, Lon: lon}
	if err := g.Validate(); err != nil {
		return nil, err
	}
	return g, nil
}

// Validate checks the structural invariants of the graph: array lengths agree,
// offsets start at 0 and are monotonic, every target is in range, and every
// weight is at least 1 ms. Zero-weight edges are rejected because they make
// witness searches and node ordering in Contraction Hierarchies ambiguous.
func (g *Graph) Validate() error {
	n := g.NumNodes()
	if len(g.Lon) != n {
		return errors.New("graph: lat/lon length mismatch")
	}
	if len(g.Offsets) != n+1 {
		return fmt.Errorf("graph: offsets length %d, want %d", len(g.Offsets), n+1)
	}
	if len(g.Weights) != len(g.Targets) {
		return errors.New("graph: targets/weights length mismatch")
	}
	if g.Offsets[0] != 0 {
		return errors.New("graph: offsets[0] must be 0")
	}
	for i := 0; i < n; i++ {
		if g.Offsets[i+1] < g.Offsets[i] {
			return fmt.Errorf("graph: offsets not monotonic at node %d", i)
		}
	}
	if int(g.Offsets[n]) != len(g.Targets) {
		return errors.New("graph: final offset does not match edge count")
	}
	for _, t := range g.Targets {
		if int(t) >= n {
			return fmt.Errorf("graph: edge target %d out of range", t)
		}
	}
	for i, w := range g.Weights {
		if w < 1 {
			return fmt.Errorf("graph: edge %d has weight %d, want >= 1 ms", i, w)
		}
	}
	return nil
}

// Edges returns every edge of the graph as an Edge list, ordered by source
// node and, within a node, by CSR position. It allocates a new slice.
func (g *Graph) Edges() []Edge {
	out := make([]Edge, 0, g.NumEdges())
	for u := 0; u < g.NumNodes(); u++ {
		for i := g.Offsets[u]; i < g.Offsets[u+1]; i++ {
			out = append(out, Edge{From: uint32(u), To: g.Targets[i], Weight: g.Weights[i]})
		}
	}
	return out
}

// Reverse returns the transpose graph: every edge u->v with weight w becomes
// v->u with weight w. The result has the same node count and shares Lat and
// Lon with g by reference (both graphs are immutable, so this is safe).
//
// It is used by bidirectional Dijkstra (the backward search runs on the
// transpose) and by CH preprocessing (in-neighbours of a node).
//
// The construction is a counting sort by target in O(n + m). Within each
// reversed node, entries are ordered by original source ID ascending, so the
// output is deterministic.
func (g *Graph) Reverse() *Graph {
	n := g.NumNodes()
	m := g.NumEdges()
	offsets := make([]uint32, n+1)
	for _, t := range g.Targets {
		offsets[t+1]++
	}
	for i := 0; i < n; i++ {
		offsets[i+1] += offsets[i]
	}
	targets := make([]uint32, m)
	weights := make([]uint32, m)
	pos := make([]uint32, n)
	copy(pos, offsets[:n])
	for u := 0; u < n; u++ {
		for i := g.Offsets[u]; i < g.Offsets[u+1]; i++ {
			v := g.Targets[i]
			p := pos[v]
			targets[p] = uint32(u)
			weights[p] = g.Weights[i]
			pos[v]++
		}
	}
	return &Graph{Offsets: offsets, Targets: targets, Weights: weights, Lat: g.Lat, Lon: g.Lon}
}

// ---- serialization ----

const (
	magic   = "RGPH"
	version = 1
	// maxCount guards against huge allocations from a corrupt header.
	maxCount = 1 << 30
)

type header struct {
	Magic    [4]byte
	Version  uint32
	NumNodes uint32
	NumEdges uint32
}

// Write serializes the graph in a little-endian binary format.
func (g *Graph) Write(w io.Writer) error {
	h := header{Version: version, NumNodes: uint32(g.NumNodes()), NumEdges: uint32(g.NumEdges())}
	copy(h.Magic[:], magic)
	if err := binary.Write(w, binary.LittleEndian, h); err != nil {
		return err
	}
	for _, data := range []any{g.Offsets, g.Targets, g.Weights, g.Lat, g.Lon} {
		if err := binary.Write(w, binary.LittleEndian, data); err != nil {
			return err
		}
	}
	return nil
}

// Read deserializes a graph written by Write and validates it.
func Read(r io.Reader) (*Graph, error) {
	var h header
	if err := binary.Read(r, binary.LittleEndian, &h); err != nil {
		return nil, fmt.Errorf("graph: reading header: %w", err)
	}
	if string(h.Magic[:]) != magic {
		return nil, errors.New("graph: bad magic, not a graph file")
	}
	if h.Version != version {
		return nil, fmt.Errorf("graph: unsupported version %d", h.Version)
	}
	if h.NumNodes > maxCount || h.NumEdges > maxCount {
		return nil, errors.New("graph: header counts implausibly large")
	}

	g := &Graph{
		Offsets: make([]uint32, h.NumNodes+1),
		Targets: make([]uint32, h.NumEdges),
		Weights: make([]uint32, h.NumEdges),
		Lat:     make([]float64, h.NumNodes),
		Lon:     make([]float64, h.NumNodes),
	}
	for _, data := range []any{g.Offsets, g.Targets, g.Weights, g.Lat, g.Lon} {
		if err := binary.Read(r, binary.LittleEndian, data); err != nil {
			return nil, fmt.Errorf("graph: reading body: %w", err)
		}
	}
	if err := g.Validate(); err != nil {
		return nil, err
	}
	return g, nil
}

// WriteFile writes the graph to path.
func (g *Graph) WriteFile(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(f)
	if err := g.Write(bw); err != nil {
		f.Close()
		return err
	}
	if err := bw.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ReadFile reads a graph from path.
func ReadFile(path string) (*Graph, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Read(bufio.NewReader(f))
}
