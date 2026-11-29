package graph

// StronglyConnectedComponents labels every node with a component ID using
// an iterative version of Tarjan's algorithm (an explicit stack instead of
// recursion, so a long chain of road nodes cannot overflow the goroutine
// stack). It returns comp[v] for each node and the number of components.
// Component IDs are assigned in the order Tarjan completes them, which is
// deterministic for a given graph. Runs in O(n + m) time.
func (g *Graph) StronglyConnectedComponents() (comp []uint32, count int) {
	n := g.NumNodes()
	const unvisited = ^uint32(0)
	index := make([]uint32, n)
	low := make([]uint32, n)
	comp = make([]uint32, n)
	onStack := make([]bool, n)
	for i := range index {
		index[i] = unvisited
	}
	var stack []uint32 // Tarjan's component stack
	type frame struct {
		v    uint32
		next uint32 // next edge index to explore
	}
	var call []frame // explicit DFS call stack
	var counter uint32

	for root := 0; root < n; root++ {
		if index[root] != unvisited {
			continue
		}
		call = append(call, frame{uint32(root), g.Offsets[root]})
		index[root], low[root] = counter, counter
		counter++
		stack = append(stack, uint32(root))
		onStack[root] = true

		for len(call) > 0 {
			f := &call[len(call)-1]
			v := f.v
			if f.next < g.Offsets[v+1] {
				w := g.Targets[f.next]
				f.next++
				if index[w] == unvisited {
					index[w], low[w] = counter, counter
					counter++
					stack = append(stack, w)
					onStack[w] = true
					call = append(call, frame{w, g.Offsets[w]})
				} else if onStack[w] && index[w] < low[v] {
					low[v] = index[w]
				}
				continue
			}
			// All edges of v explored: pop the frame.
			call = call[:len(call)-1]
			if len(call) > 0 {
				p := call[len(call)-1].v
				if low[v] < low[p] {
					low[p] = low[v]
				}
			}
			if low[v] == index[v] {
				for {
					w := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					onStack[w] = false
					comp[w] = uint32(count)
					if w == v {
						break
					}
				}
				count++
			}
		}
	}
	return comp, count
}

// LargestSCC returns a mask of the nodes in the largest strongly connected
// component. Ties are broken by the smaller component ID (deterministic).
func (g *Graph) LargestSCC() []bool {
	comp, count := g.StronglyConnectedComponents()
	keep := make([]bool, g.NumNodes())
	if count == 0 {
		return keep
	}
	sizes := make([]int, count)
	for _, c := range comp {
		sizes[c]++
	}
	best := 0
	for c := 1; c < count; c++ {
		if sizes[c] > sizes[best] {
			best = c
		}
	}
	for v, c := range comp {
		keep[v] = int(c) == best
	}
	return keep
}

// Induced returns the subgraph on the nodes with keep[v] == true. Kept nodes
// are renumbered 0..k-1 in increasing order of their old IDs; remap[old] is
// the new ID, or ^uint32(0) for dropped nodes. Edges with a dropped endpoint
// are removed. Coordinates are copied.
func (g *Graph) Induced(keep []bool) (sub *Graph, remap []uint32) {
	n := g.NumNodes()
	remap = make([]uint32, n)
	var lat, lon []float64
	k := uint32(0)
	for v := 0; v < n; v++ {
		if keep[v] {
			remap[v] = k
			k++
			lat = append(lat, g.Lat[v])
			lon = append(lon, g.Lon[v])
		} else {
			remap[v] = ^uint32(0)
		}
	}
	offsets := make([]uint32, k+1)
	targets := make([]uint32, 0, g.NumEdges())
	weights := make([]uint32, 0, g.NumEdges())
	for v := 0; v < n; v++ {
		if !keep[v] {
			continue
		}
		for i := g.Offsets[v]; i < g.Offsets[v+1]; i++ {
			if t := g.Targets[i]; keep[t] {
				targets = append(targets, remap[t])
				weights = append(weights, g.Weights[i])
			}
		}
		offsets[remap[v]+1] = uint32(len(targets))
	}
	if lat == nil {
		lat, lon = []float64{}, []float64{}
	}
	return &Graph{Offsets: offsets, Targets: targets, Weights: weights, Lat: lat, Lon: lon}, remap
}
