package algo

// Item is a priority-queue entry.
type Item struct {
	Key  uint64
	Node uint32
}

// less orders by key, then by node ID. The node tie-break makes the pop
// order depend only on the set of entries, not on the order they were
// pushed, which keeps every algorithm deterministic.
func less(a, b Item) bool {
	return a.Key < b.Key || (a.Key == b.Key && a.Node < b.Node)
}

// Heap is a typed binary min-heap with lazy deletion: instead of a
// decrease-key operation, callers push a new entry when a distance improves
// and skip stale entries when popping.
//
// Why typed and lazy: container/heap stores entries behind an interface and
// calls Less/Swap through method values, which costs an indirect call per
// comparison and, for Push/Pop, boxes each item into an interface (an
// allocation). A concrete heap avoids both; BenchmarkHeap* measures the
// difference. Lazy deletion avoids maintaining a node->heap-position index,
// which is simpler and, for road graphs with low degree, rarely produces
// many stale entries.
type Heap struct {
	items []Item
}

// Len returns the number of entries, including stale ones.
func (h *Heap) Len() int { return len(h.items) }

// Reset empties the heap and keeps its capacity.
func (h *Heap) Reset() { h.items = h.items[:0] }

// Min returns the smallest entry without removing it. The heap must be
// non-empty.
func (h *Heap) Min() Item { return h.items[0] }

// Push adds an entry.
func (h *Heap) Push(key uint64, node uint32) {
	h.items = append(h.items, Item{key, node})
	it := h.items
	i := len(it) - 1
	x := it[i]
	for i > 0 {
		p := (i - 1) / 2
		if !less(x, it[p]) {
			break
		}
		it[i] = it[p]
		i = p
	}
	it[i] = x
}

// Pop removes and returns the smallest entry. The heap must be non-empty.
func (h *Heap) Pop() Item {
	it := h.items
	top := it[0]
	n := len(it) - 1
	x := it[n]
	h.items = it[:n]
	if n == 0 {
		return top
	}
	it = h.items
	i := 0
	for {
		c := 2*i + 1
		if c >= n {
			break
		}
		if c+1 < n && less(it[c+1], it[c]) {
			c++
		}
		if !less(it[c], x) {
			break
		}
		it[i] = it[c]
		i = c
	}
	it[i] = x
	return top
}
