### Benchmark: Andorra (OSM, committed fixture)

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 16119 nodes, 30964 edges; CH adds 29091 shortcuts (0.94 per edge)
- Queries: 1000 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.03 s (witness limit 500, priority 2*ED + 1*CN + 1*level)
- Memory: graph arrays 0.6 MB, CH arrays 1.2 MB; Go heap 0.6 MB (graph) / 1.5 MB (graph + CH)
- Run at 2026-11-28T12:28:17Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 389.3 µs | 394.1 µs | 721.3 µs | 915.1 µs | 8053 | 15194 | 1.0x | 1.0x |
| bidir | 212.2 µs | 229.3 µs | 379.9 µs | 424.2 µs | 4478 | 8402 | 1.8x | 1.8x |
| astar | 316.6 µs | 285.5 µs | 716.9 µs | 850.7 µs | 5437 | 10136 | 1.2x | 1.5x |
| ch | 14.0 µs | 12.4 µs | 24.6 µs | 48.9 µs | 31 | 61 | 27.9x | 262.3x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 7983 | 15169 | 16108 |
| bidir | 4612 | 8097 | 11298 |
| astar | 4846 | 12535 | 15694 |
| ch | 30 | 43 | 57 |

**Batch query scaling** (best of 3)

| Algorithm | Workers | Queries/s | Speed-up |
|---|---:|---:|---:|
| ch | 1 | 69915 | 1.00x |
| ch | 2 | 127985 | 1.83x |
| dijkstra | 1 | 2903 | 1.00x |
| dijkstra | 2 | 5757 | 1.98x |

**Snapping** (2000 random points in the bounding box): grid 19.4 µs, brute force 663.1 µs (34x); grid build 0.3 ms
