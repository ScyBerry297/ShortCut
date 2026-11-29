### Benchmark: Synthetic 1M grid, CH with stall-on-demand

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 999544 nodes, 3456318 edges; CH adds 3190254 shortcuts (0.92 per edge)
- Queries: 1000 random pairs, seed 1; CH stall-on-demand: true
- CH preprocessing: 65.82 s (witness limit 500, priority 2*ED + 1*CN + 1*level)
- Memory: graph arrays 47.6 MB, CH arrays 118.3 MB; Go heap 47.7 MB (graph) / 139.5 MB (graph + CH)
- Run at 2026-11-28T12:23:18Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 77.96 ms | 75.16 ms | 155.30 ms | 177.51 ms | 495422 | 1714250 | 1.0x | 1.0x |
| ch | 87.4 µs | 80.1 µs | 166.4 µs | 222.5 µs | 164 | 461 | 891.6x | 3026.8x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 486116 | 941658 | 997687 |
| ch | 165 | 218 | 260 |

**Snapping** (2000 random points in the bounding box): grid 2.9 µs, brute force 41.79 ms (14279x); grid build 20.1 ms
