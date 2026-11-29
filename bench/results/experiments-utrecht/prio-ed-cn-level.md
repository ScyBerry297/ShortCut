### Benchmark: Utrecht [prio-ed-cn-level]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 30910 nodes, 56429 edges; CH adds 54052 shortcuts (0.96 per edge)
- Queries: 500 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.28 s (witness limit 500, priority 1*ED + 1*CN + 1*level)
- Memory: graph arrays 1.1 MB, CH arrays 2.1 MB; Go heap 1.1 MB (graph) / 2.8 MB (graph + CH)
- Run at 2026-11-28T11:34:11Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 1.19 ms | 1.18 ms | 2.26 ms | 2.41 ms | 15448 | 27840 | 1.0x | 1.0x |
| ch | 15.5 µs | 15.1 µs | 23.6 µs | 47.0 µs | 76 | 330 | 76.5x | 203.6x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 15347 | 29243 | 30801 |
| ch | 78 | 117 | 150 |

**Snapping** (2000 random points in the bounding box): grid 3.8 µs, brute force 1.32 ms (347x); grid build 0.8 ms
