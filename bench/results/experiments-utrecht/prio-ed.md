### Benchmark: Utrecht [prio-ed]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 30910 nodes, 56429 edges; CH adds 54687 shortcuts (0.97 per edge)
- Queries: 500 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.59 s (witness limit 500, priority 1*ED + 0*CN + 0*level)
- Memory: graph arrays 1.1 MB, CH arrays 2.1 MB; Go heap 1.1 MB (graph) / 2.9 MB (graph + CH)
- Run at 2026-11-28T11:34:09Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 1.17 ms | 1.14 ms | 2.24 ms | 2.38 ms | 15448 | 27840 | 1.0x | 1.0x |
| ch | 23.4 µs | 21.2 µs | 39.9 µs | 69.3 µs | 150 | 396 | 49.7x | 102.7x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 15347 | 29243 | 30801 |
| ch | 146 | 259 | 350 |

**Snapping** (2000 random points in the bounding box): grid 3.8 µs, brute force 1.31 ms (346x); grid build 0.6 ms
