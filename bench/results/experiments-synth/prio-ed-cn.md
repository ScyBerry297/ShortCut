### Benchmark: Synthetic 1M grid [prio-ed-cn]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 999544 nodes, 3456318 edges; CH adds 3389884 shortcuts (0.98 per edge)
- Queries: 300 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 76.37 s (witness limit 500, priority 1*ED + 1*CN + 0*level)
- Memory: graph arrays 47.6 MB, CH arrays 121.5 MB; Go heap 47.7 MB (graph) / 141.9 MB (graph + CH)
- Run at 2026-11-28T11:57:15Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 83.47 ms | 81.69 ms | 164.99 ms | 182.76 ms | 503425 | 1741923 | 1.0x | 1.0x |
| ch | 233.6 µs | 226.0 µs | 403.1 µs | 483.2 µs | 505 | 3070 | 357.4x | 996.6x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 508286 | 941258 | 995892 |
| ch | 507 | 748 | 888 |

**Snapping** (2000 random points in the bounding box): grid 3.5 µs, brute force 43.63 ms (12613x); grid build 23.2 ms
