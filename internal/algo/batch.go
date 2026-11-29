package algo

import (
	"fmt"
	"sync"
	"sync/atomic"
)

// BatchQuery answers many queries with a pool of goroutines. Each worker
// creates its own Router via newRouter (and therefore its own Workspace);
// the graph behind the routers is shared and only read, so no locking is
// needed. Results are returned in input order. Work is handed out in small
// chunks through an atomic counter so slow queries do not leave workers idle.
// The first query error (for example an out-of-range node) is returned.
func BatchQuery(newRouter func() Router, pairs [][2]uint32, workers int, opts Options) ([]Result, error) {
	if workers < 1 {
		workers = 1
	}
	results := make([]Result, len(pairs))
	const chunk = 16
	var next atomic.Int64
	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := newRouter()
			for {
				lo := int(next.Add(chunk)) - chunk
				if lo >= len(pairs) {
					return
				}
				hi := min(lo+chunk, len(pairs))
				for i := lo; i < hi; i++ {
					res, err := r.Query(pairs[i][0], pairs[i][1], opts)
					if err != nil {
						once.Do(func() { firstErr = fmt.Errorf("query %d: %w", i, err) })
						return
					}
					results[i] = res
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return results, nil
}

// Pool hands out Routers to concurrent callers (for example HTTP handlers).
// At most max routers ever exist: each owns O(n) workspace memory (about
// 32 bytes per node per search direction, so ~64 MB for a bidirectional
// router on a 1M-node graph), and an unbounded pool could exhaust RAM under
// a burst of requests. Routers are created lazily; when all max are busy,
// Get waits for one to be returned. A buffered channel is used instead of
// sync.Pool because sync.Pool may drop its contents at any garbage
// collection, which would cost a fresh O(n) allocation on the next request.
type Pool struct {
	newRouter func() Router
	idle      chan Router
	tokens    chan struct{} // one token per router that may still be created
}

// NewPool creates a pool that holds at most max routers.
func NewPool(newRouter func() Router, max int) *Pool {
	if max < 1 {
		max = 1
	}
	p := &Pool{newRouter: newRouter, idle: make(chan Router, max), tokens: make(chan struct{}, max)}
	for i := 0; i < max; i++ {
		p.tokens <- struct{}{}
	}
	return p
}

// Get returns an idle router, creates one if the limit allows, or waits for
// one to be returned.
func (p *Pool) Get() Router {
	select {
	case r := <-p.idle:
		return r
	default:
	}
	select {
	case r := <-p.idle:
		return r
	case <-p.tokens:
		return p.newRouter()
	}
}

// Put returns a router obtained from Get.
func (p *Pool) Put(r Router) { p.idle <- r }

// Query borrows a router, runs one query and returns the router.
func (p *Pool) Query(src, dst uint32, opts Options) (Result, error) {
	r := p.Get()
	defer p.Put(r)
	return r.Query(src, dst, opts)
}
