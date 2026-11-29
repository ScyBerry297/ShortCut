package algo

// Workspace holds the per-node arrays of one search direction. Allocating
// these O(n) arrays per query would dominate the cost of a CH query (a few
// hundred settled nodes on a graph of a million), so a Workspace is created
// once and reused.
//
// Resetting uses version stamps: a node's entries are valid only if
// stamp[v] == cur. Reset increments cur, which invalidates every node in
// O(1). When cur wraps around (after 2^32-1 resets) the stamps are cleared
// once, so a stale stamp can never collide with a new version.
//
// A Workspace is not safe for concurrent use.
type Workspace struct {
	dist       []uint64
	parent     []uint32
	parentEdge []uint32 // index of the edge used to reach the node (CH unpacking)
	aux        []uint64 // per-algorithm extra value, e.g. the A* heuristic
	stamp      []uint32 // label valid iff stamp[v] == cur
	settled    []uint32 // settled iff settled[v] == cur
	cur        uint32
	Heap       Heap
}

// NewWorkspace allocates a workspace for a graph with n nodes.
func NewWorkspace(n int) *Workspace {
	return &Workspace{
		dist:       make([]uint64, n),
		parent:     make([]uint32, n),
		parentEdge: make([]uint32, n),
		aux:        make([]uint64, n),
		stamp:      make([]uint32, n),
		settled:    make([]uint32, n),
		cur:        0,
	}
}

// Size returns the number of nodes the workspace was created for.
func (w *Workspace) Size() int { return len(w.dist) }

// Reset invalidates all labels in O(1) (amortised) and empties the heap.
func (w *Workspace) Reset() {
	w.cur++
	if w.cur == 0 {
		clear(w.stamp)
		clear(w.settled)
		w.cur = 1
	}
	w.Heap.Reset()
}

// Labelled reports whether v has a tentative distance in this search.
func (w *Workspace) Labelled(v uint32) bool { return w.stamp[v] == w.cur }

// Dist returns v's tentative distance, or Infinity if unlabelled.
func (w *Workspace) Dist(v uint32) uint64 {
	if w.stamp[v] != w.cur {
		return Infinity
	}
	return w.dist[v]
}

// Parent returns the predecessor of v and the edge index used to reach it.
// Only meaningful if v is labelled.
func (w *Workspace) Parent(v uint32) (parent, edge uint32) {
	return w.parent[v], w.parentEdge[v]
}

// Aux returns the auxiliary value stored for a labelled node.
func (w *Workspace) Aux(v uint32) uint64 { return w.aux[v] }

// Set labels v with distance d, predecessor p and edge index e.
func (w *Workspace) Set(v uint32, d uint64, p, e uint32) {
	w.stamp[v] = w.cur
	w.dist[v] = d
	w.parent[v] = p
	w.parentEdge[v] = e
}

// SetAux stores the auxiliary value of a labelled node.
func (w *Workspace) SetAux(v uint32, x uint64) { w.aux[v] = x }

// Settled reports whether v has been settled in this search.
func (w *Workspace) Settled(v uint32) bool { return w.settled[v] == w.cur }

// MarkSettled marks v as settled.
func (w *Workspace) MarkSettled(v uint32) { w.settled[v] = w.cur }

// PathTo follows parent pointers from v back to the search root and returns
// the nodes root..v. v must be labelled.
func (w *Workspace) PathTo(v uint32) []uint32 {
	var path []uint32
	for x := v; x != NoNode; x = w.parent[x] {
		path = append(path, x)
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

// setCur is a test hook to force a version wrap-around.
func (w *Workspace) setCur(c uint32) { w.cur = c }
