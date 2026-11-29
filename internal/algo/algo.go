// Package algo implements the point-to-point shortest-path baselines:
// Dijkstra (the oracle every other algorithm is tested against),
// bidirectional Dijkstra and A*. It also provides the shared pieces that the
// Contraction Hierarchies package builds on: the typed heap, the reusable
// per-goroutine Workspace, the Result/Stats types, batch querying and a
// router pool.
//
// Counting conventions (identical in every algorithm, including CH):
//
//   - NodesSettled: nodes popped from a priority queue with a current
//     (non-stale) key and then processed. A node settled by both directions
//     of a bidirectional search counts twice.
//   - EdgesRelaxed: every outgoing edge examined while processing a settled
//     node, whether or not it improved a distance.
//
// Both counters are deterministic for a given graph and query, which is what
// the CI benchmark gate relies on.
package algo

import (
	"errors"
	"fmt"
	"time"
)

// NoNode marks "no node" in parent arrays and similar places.
const NoNode = ^uint32(0)

// Infinity is the distance of an unreached node.
const Infinity = ^uint64(0)

// ErrNodeOutOfRange is returned when a query names a node that does not exist.
var ErrNodeOutOfRange = errors.New("algo: node ID out of range")

// Stats are the per-query work counters. See the package comment for the
// exact definitions.
type Stats struct {
	NodesSettled int
	EdgesRelaxed int
	Duration     time.Duration
}

// Result is the answer to one query.
type Result struct {
	Found    bool
	Distance uint64   // milliseconds
	Path     []uint32 // nodes of the original graph, src first, dst last
	Stats    Stats
	// Settled lists settled nodes in settle order; filled only when
	// Options.RecordSettled is set. For bidirectional searches it holds the
	// forward search and SettledBackward the backward search.
	Settled         []uint32
	SettledBackward []uint32
}

// Options control optional per-query behaviour.
type Options struct {
	RecordSettled bool
}

// Router answers shortest-path queries. Implementations own a Workspace and
// are NOT safe for concurrent use; create one per goroutine (see Pool and
// BatchQuery). The graph data they read is shared and read-only.
type Router interface {
	Query(src, dst uint32, opts Options) (Result, error)
}

// checkRange validates query endpoints.
func checkRange(src, dst uint32, n int) error {
	if int(src) >= n || int(dst) >= n {
		return fmt.Errorf("%w: src=%d dst=%d, graph has %d nodes", ErrNodeOutOfRange, src, dst, n)
	}
	return nil
}

// trivial returns the answer for src == dst.
func trivial(src uint32, opts Options, start time.Time) Result {
	r := Result{Found: true, Distance: 0, Path: []uint32{src}}
	if opts.RecordSettled {
		r.Settled = []uint32{src}
	}
	r.Stats.Duration = time.Since(start)
	return r
}
