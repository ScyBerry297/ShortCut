### Benchmark: Synthetic road-like grid, 1000x1000 (NOT real data)

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 999544 nodes, 3456318 edges; CH adds 3190254 shortcuts (0.92 per edge)
- Queries: 1000 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 65.82 s (witness limit 500, priority 2*ED + 1*CN + 1*level)
- Memory: graph arrays 47.6 MB, CH arrays 118.3 MB; Go heap 47.7 MB (graph) / 139.5 MB (graph + CH)
- Run at 2026-11-28T12:31:33Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 74.00 ms | 71.83 ms | 145.22 ms | 160.55 ms | 495422 | 1714250 | 1.0x | 1.0x |
| bidir | 64.87 ms | 53.62 ms | 161.39 ms | 188.79 ms | 326038 | 1128875 | 1.1x | 1.5x |
| astar | 34.33 ms | 18.72 ms | 119.30 ms | 175.31 ms | 154435 | 535160 | 2.2x | 3.2x |
| ch | 121.3 µs | 111.0 µs | 225.7 µs | 311.2 µs | 241 | 988 | 610.1x | 2055.7x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 486116 | 941658 | 997687 |
| bidir | 285741 | 751023 | 926964 |
| astar | 100552 | 489370 | 882363 |
| ch | 242 | 338 | 432 |

**Batch query scaling** (best of 3)

| Algorithm | Workers | Queries/s | Speed-up |
|---|---:|---:|---:|
| ch | 1 | 11406 | 1.00x |
| ch | 2 | 21234 | 1.86x |
| dijkstra | 1 | 13 | 1.00x |
| dijkstra | 2 | 26 | 2.06x |

**Snapping** (2000 random points in the bounding box): grid 3.0 µs, brute force 42.13 ms (13881x); grid build 23.3 ms
