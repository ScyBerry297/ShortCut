### Benchmark: Utrecht [limit50]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 30910 nodes, 56429 edges; CH adds 54116 shortcuts (0.96 per edge)
- Queries: 500 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.25 s (witness limit 50, priority 1*ED + 1*CN + 1*level)
- Memory: graph arrays 1.1 MB, CH arrays 2.1 MB; Go heap 1.1 MB (graph) / 2.8 MB (graph + CH)
- Run at 2026-11-28T11:34:05Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 1.22 ms | 1.18 ms | 2.31 ms | 2.48 ms | 15448 | 27840 | 1.0x | 1.0x |
| ch | 17.9 µs | 17.0 µs | 27.3 µs | 54.1 µs | 76 | 341 | 67.9x | 204.2x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 15347 | 29243 | 30801 |
| ch | 78 | 117 | 142 |

**Snapping** (2000 random points in the bounding box): grid 3.9 µs, brute force 1.34 ms (342x); grid build 0.6 ms
