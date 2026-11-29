### Benchmark: Utrecht [prio-ed-cn]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 30910 nodes, 56429 edges; CH adds 52371 shortcuts (0.93 per edge)
- Queries: 500 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.24 s (witness limit 500, priority 1*ED + 1*CN + 0*level)
- Memory: graph arrays 1.1 MB, CH arrays 2.1 MB; Go heap 1.1 MB (graph) / 2.8 MB (graph + CH)
- Run at 2026-11-28T11:34:10Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 1.18 ms | 1.15 ms | 2.27 ms | 2.37 ms | 15448 | 27840 | 1.0x | 1.0x |
| ch | 17.5 µs | 16.0 µs | 29.4 µs | 62.7 µs | 79 | 334 | 67.4x | 196.4x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 15347 | 29243 | 30801 |
| ch | 79 | 122 | 166 |

**Snapping** (2000 random points in the bounding box): grid 3.9 µs, brute force 1.34 ms (339x); grid build 0.6 ms
