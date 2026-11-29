### Benchmark: Utrecht [prio-lazy]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 30910 nodes, 56429 edges; CH adds 55326 shortcuts (0.98 per edge)
- Queries: 500 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.14 s (witness limit 500, priority 1*ED + 1*CN + 1*level)
- Memory: graph arrays 1.1 MB, CH arrays 2.2 MB; Go heap 1.1 MB (graph) / 2.9 MB (graph + CH)
- Run at 2026-11-28T11:34:14Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 1.21 ms | 1.16 ms | 2.30 ms | 2.79 ms | 15448 | 27840 | 1.0x | 1.0x |
| ch | 15.4 µs | 14.8 µs | 23.1 µs | 49.3 µs | 77 | 368 | 78.6x | 201.6x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 15347 | 29243 | 30801 |
| ch | 77 | 116 | 140 |

**Snapping** (2000 random points in the bounding box): grid 3.7 µs, brute force 1.31 ms (350x); grid build 0.9 ms
