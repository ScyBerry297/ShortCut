### Benchmark: Synthetic 1M grid [limit500]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 999544 nodes, 3456318 edges; CH adds 3637808 shortcuts (1.05 per edge)
- Queries: 300 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 84.47 s (witness limit 500, priority 1*ED + 1*CN + 1*level)
- Memory: graph arrays 47.6 MB, CH arrays 125.5 MB; Go heap 47.7 MB (graph) / 144.8 MB (graph + CH)
- Run at 2026-11-28T11:37:48Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 83.21 ms | 78.00 ms | 166.41 ms | 181.51 ms | 503425 | 1741923 | 1.0x | 1.0x |
| ch | 205.1 µs | 196.5 µs | 338.8 µs | 416.7 µs | 423 | 2580 | 405.8x | 1190.3x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 508286 | 941258 | 995892 |
| ch | 431 | 610 | 724 |

**Snapping** (2000 random points in the bounding box): grid 3.4 µs, brute force 45.23 ms (13317x); grid build 24.2 ms
