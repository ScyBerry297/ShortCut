### Benchmark: Synthetic 1M grid [prio-2ed-cn-level]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 999544 nodes, 3456318 edges; CH adds 3190254 shortcuts (0.92 per edge)
- Queries: 300 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 66.67 s (witness limit 500, priority 2*ED + 1*CN + 1*level)
- Memory: graph arrays 47.6 MB, CH arrays 118.3 MB; Go heap 47.7 MB (graph) / 139.5 MB (graph + CH)
- Run at 2026-11-28T12:01:01Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 83.67 ms | 81.80 ms | 167.45 ms | 195.15 ms | 503425 | 1741923 | 1.0x | 1.0x |
| ch | 153.7 µs | 144.5 µs | 268.6 µs | 379.1 µs | 242 | 994 | 544.5x | 2079.1x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 508286 | 941258 | 995892 |
| ch | 244 | 338 | 378 |

**Snapping** (2000 random points in the bounding box): grid 3.3 µs, brute force 41.78 ms (12666x); grid build 21.7 ms
