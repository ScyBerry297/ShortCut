### Benchmark: Synthetic 1M grid [prio-ed]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 999544 nodes, 3456318 edges; CH adds 3478876 shortcuts (1.01 per edge)
- Queries: 300 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 888.12 s (witness limit 500, priority 1*ED + 0*CN + 0*level)
- Memory: graph arrays 47.6 MB, CH arrays 123.0 MB; Go heap 47.7 MB (graph) / 142.9 MB (graph + CH)
- Run at 2026-11-28T11:55:19Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 85.16 ms | 80.77 ms | 172.33 ms | 189.73 ms | 503425 | 1741923 | 1.0x | 1.0x |
| ch | 3.65 ms | 2.73 ms | 9.60 ms | 14.00 ms | 18265 | 75151 | 23.3x | 27.6x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 508286 | 941258 | 995892 |
| ch | 13647 | 51486 | 86851 |

**Snapping** (2000 random points in the bounding box): grid 3.4 µs, brute force 46.70 ms (13587x); grid build 22.7 ms
