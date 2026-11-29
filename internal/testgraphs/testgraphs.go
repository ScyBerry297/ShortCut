// Package testgraphs provides graphs and checks shared by the tests of
// several packages: random graphs, grid graphs, the committed real-data
// fixture, random query pairs and a path validator. It is only imported
// from _test.go files and command-line test tooling.
package testgraphs

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/ScyBerry297/routing-engine/internal/graph"
	"github.com/ScyBerry297/routing-engine/internal/osm"
)

// Random returns a random directed graph with n nodes and m edges (self
// loops and parallel edges included on purpose), weights in [1, maxW] and
// random coordinates in a 0.1-degree box. It is generally not strongly
// connected, so tests also exercise unreachable targets.
func Random(n, m int, maxW uint32, seed int64) *graph.Graph {
	rng := rand.New(rand.NewSource(seed))
	lat := make([]float64, n)
	lon := make([]float64, n)
	for i := range lat {
		lat[i] = 15 + rng.Float64()*0.1
		lon[i] = 73 + rng.Float64()*0.1
	}
	edges := make([]graph.Edge, m)
	for i := range edges {
		edges[i] = graph.Edge{
			From:   uint32(rng.Intn(n)),
			To:     uint32(rng.Intn(n)),
			Weight: 1 + uint32(rng.Intn(int(maxW))),
		}
	}
	g, err := graph.Build(lat, lon, edges)
	if err != nil {
		panic(err) // inputs are constructed valid
	}
	return g
}

// Grid returns a w x h grid with edges in both directions between
// 4-neighbours; each direction gets an independent random weight in
// [1, maxW]. With maxW = 1 it has many equal-length shortest paths, which
// is a good stress test for tie handling.
func Grid(w, h int, maxW uint32, seed int64) *graph.Graph {
	rng := rand.New(rand.NewSource(seed))
	n := w * h
	lat := make([]float64, n)
	lon := make([]float64, n)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			lat[y*w+x] = 15 + float64(y)*0.001
			lon[y*w+x] = 73 + float64(x)*0.001
		}
	}
	var edges []graph.Edge
	add := func(a, b int) {
		edges = append(edges,
			graph.Edge{From: uint32(a), To: uint32(b), Weight: 1 + uint32(rng.Intn(int(maxW)))},
			graph.Edge{From: uint32(b), To: uint32(a), Weight: 1 + uint32(rng.Intn(int(maxW)))})
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x+1 < w {
				add(y*w+x, y*w+x+1)
			}
			if y+1 < h {
				add(y*w+x, (y+1)*w+x)
			}
		}
	}
	g, err := graph.Build(lat, lon, edges)
	if err != nil {
		panic(err)
	}
	return g
}

// FixturePBF returns the absolute path of the committed Andorra extract.
func FixturePBF() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "andorra.osm.pbf")
}

var (
	fixtureOnce sync.Once
	fixture     *graph.Graph
	fixtureErr  error
)

// Fixture returns the road graph built from the committed real extract.
// It is built once per test binary and must be treated as read-only.
func Fixture() (*graph.Graph, error) {
	fixtureOnce.Do(func() {
		fixture, _, fixtureErr = osm.FromFile(FixturePBF(), 0)
	})
	return fixture, fixtureErr
}

// Pairs returns count random (src, dst) pairs over n nodes.
func Pairs(n, count int, seed int64) [][2]uint32 {
	rng := rand.New(rand.NewSource(seed))
	out := make([][2]uint32, count)
	for i := range out {
		out[i] = [2]uint32{uint32(rng.Intn(n)), uint32(rng.Intn(n))}
	}
	return out
}

// PathCost checks that path is a walk in g from src to dst and returns its
// cost, using the cheapest edge between consecutive nodes.
func PathCost(g *graph.Graph, path []uint32, src, dst uint32) (uint64, error) {
	if len(path) == 0 {
		return 0, fmt.Errorf("empty path")
	}
	if path[0] != src || path[len(path)-1] != dst {
		return 0, fmt.Errorf("path runs %d..%d, want %d..%d", path[0], path[len(path)-1], src, dst)
	}
	var total uint64
	for i := 0; i+1 < len(path); i++ {
		u, v := path[i], path[i+1]
		best := uint64(0)
		ts, ws := g.Neighbors(u)
		for k, t := range ts {
			if t == v && (best == 0 || uint64(ws[k]) < best) {
				best = uint64(ws[k])
			}
		}
		if best == 0 {
			return 0, fmt.Errorf("path step %d: no edge %d->%d", i, u, v)
		}
		total += best
	}
	return total, nil
}

// E builds a graph.Edge; a short helper for hand-written test graphs.
func E(from, to, weight uint32) graph.Edge {
	return graph.Edge{From: from, To: to, Weight: weight}
}
