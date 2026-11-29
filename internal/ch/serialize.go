package ch

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

// File format (little endian):
//
//	magic "RGCH", version uint32, numNodes uint32, numOriginalEdges uint32,
//	numUp uint32, numDown uint32,
//	rank[numNodes],
//	upOffsets[numNodes+1], upTargets[numUp], upWeights[numUp], upMiddles[numUp],
//	downOffsets[numNodes+1], downSources[numDown], downWeights[numDown], downMiddles[numDown]
//
// numOriginalEdges lets the loader detect a .ch file that belongs to a
// different graph file.
const (
	fileMagic   = "RGCH"
	fileVersion = 1
	maxCount    = 1 << 30
)

type fileHeader struct {
	Magic            [4]byte
	Version          uint32
	NumNodes         uint32
	NumOriginalEdges uint32
	NumUp            uint32
	NumDown          uint32
}

func (h *Hierarchy) arrays() []any {
	return []any{h.Rank,
		h.UpOffsets, h.UpTargets, h.UpWeights, h.UpMiddles,
		h.DownOffsets, h.DownSources, h.DownWeights, h.DownMiddles}
}

// Write serialises the hierarchy.
func (h *Hierarchy) Write(w io.Writer) error {
	hd := fileHeader{
		Version:          fileVersion,
		NumNodes:         uint32(h.NumNodes()),
		NumOriginalEdges: h.NumOriginalEdges,
		NumUp:            uint32(len(h.UpTargets)),
		NumDown:          uint32(len(h.DownSources)),
	}
	copy(hd.Magic[:], fileMagic)
	if err := binary.Write(w, binary.LittleEndian, hd); err != nil {
		return fmt.Errorf("ch: writing header: %w", err)
	}
	for _, a := range h.arrays() {
		if err := binary.Write(w, binary.LittleEndian, a); err != nil {
			return fmt.Errorf("ch: writing body: %w", err)
		}
	}
	return nil
}

// Read deserialises a hierarchy and validates its structure (Validate).
func Read(r io.Reader) (*Hierarchy, error) {
	var hd fileHeader
	if err := binary.Read(r, binary.LittleEndian, &hd); err != nil {
		return nil, fmt.Errorf("ch: reading header: %w", err)
	}
	if string(hd.Magic[:]) != fileMagic {
		return nil, errors.New("ch: bad magic, not a CH file")
	}
	if hd.Version != fileVersion {
		return nil, fmt.Errorf("ch: unsupported version %d", hd.Version)
	}
	if hd.NumNodes > maxCount || hd.NumUp > maxCount || hd.NumDown > maxCount {
		return nil, errors.New("ch: header counts implausibly large")
	}
	n, nu, nd := hd.NumNodes, hd.NumUp, hd.NumDown
	h := &Hierarchy{
		NumOriginalEdges: hd.NumOriginalEdges,
		Rank:             make([]uint32, n),
		UpOffsets:        make([]uint32, n+1),
		UpTargets:        make([]uint32, nu),
		UpWeights:        make([]uint32, nu),
		UpMiddles:        make([]uint32, nu),
		DownOffsets:      make([]uint32, n+1),
		DownSources:      make([]uint32, nd),
		DownWeights:      make([]uint32, nd),
		DownMiddles:      make([]uint32, nd),
	}
	for _, a := range h.arrays() {
		if err := binary.Read(r, binary.LittleEndian, a); err != nil {
			return nil, fmt.Errorf("ch: reading body: %w", err)
		}
	}
	if err := h.Validate(); err != nil {
		return nil, err
	}
	return h, nil
}

// Validate checks the structural invariants that a query relies on: array
// lengths, monotonic offsets, node IDs and middles in range, ranks a
// permutation, up edges going to higher rank and down entries coming from
// higher rank. It runs in O(n + m). Verify additionally checks every
// shortcut's weight against its children.
func (h *Hierarchy) Validate() error {
	n := h.NumNodes()
	if len(h.UpOffsets) != n+1 || len(h.DownOffsets) != n+1 {
		return errors.New("ch: offsets length mismatch")
	}
	for _, csr := range []struct {
		name    string
		offsets []uint32
		nbrs    []uint32
		weights []uint32
		middles []uint32
		up      bool
	}{
		{"up", h.UpOffsets, h.UpTargets, h.UpWeights, h.UpMiddles, true},
		{"down", h.DownOffsets, h.DownSources, h.DownWeights, h.DownMiddles, false},
	} {
		if len(csr.weights) != len(csr.nbrs) || len(csr.middles) != len(csr.nbrs) {
			return fmt.Errorf("ch: %s arrays have different lengths", csr.name)
		}
		if csr.offsets[0] != 0 || int(csr.offsets[n]) != len(csr.nbrs) {
			return fmt.Errorf("ch: %s offsets do not span the edge arrays", csr.name)
		}
		for v := 0; v < n; v++ {
			if csr.offsets[v+1] < csr.offsets[v] {
				return fmt.Errorf("ch: %s offsets not monotonic at node %d", csr.name, v)
			}
		}
		for i, x := range csr.nbrs {
			if int(x) >= n {
				return fmt.Errorf("ch: %s edge %d node %d out of range", csr.name, i, x)
			}
			if m := csr.middles[i]; m != NoMiddle && int(m) >= n {
				return fmt.Errorf("ch: %s edge %d middle %d out of range", csr.name, i, m)
			}
			if csr.weights[i] < 1 {
				return fmt.Errorf("ch: %s edge %d has weight 0", csr.name, i)
			}
		}
	}
	seen := make([]bool, n)
	for v, r := range h.Rank {
		if int(r) >= n || seen[r] {
			return fmt.Errorf("ch: rank array is not a permutation (node %d rank %d)", v, r)
		}
		seen[r] = true
	}
	for v := 0; v < n; v++ {
		for i := h.UpOffsets[v]; i < h.UpOffsets[v+1]; i++ {
			if h.Rank[h.UpTargets[i]] <= h.Rank[v] {
				return fmt.Errorf("ch: up edge from node %d does not go up in rank", v)
			}
		}
		for i := h.DownOffsets[v]; i < h.DownOffsets[v+1]; i++ {
			if h.Rank[h.DownSources[i]] <= h.Rank[v] {
				return fmt.Errorf("ch: down entry at node %d does not come from higher rank", v)
			}
		}
	}
	return nil
}

// WriteFile writes the hierarchy to path.
func (h *Hierarchy) WriteFile(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(f)
	if err := h.Write(bw); err != nil {
		f.Close()
		return err
	}
	if err := bw.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ReadFile reads a hierarchy from path.
func ReadFile(path string) (*Hierarchy, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Read(bufio.NewReader(f))
}

// Matches reports an error if the hierarchy was not built from a graph with
// numNodes nodes and numEdges edges (a mismatched pair of .graph/.ch files).
func (h *Hierarchy) Matches(numNodes, numEdges int) error {
	if h.NumNodes() != numNodes || int(h.NumOriginalEdges) != numEdges {
		return fmt.Errorf("ch: hierarchy is for a graph with %d nodes/%d edges, but the graph has %d/%d",
			h.NumNodes(), h.NumOriginalEdges, numNodes, numEdges)
	}
	return nil
}
