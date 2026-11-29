### Benchmark: Utrecht [prio-2ed-cn-level]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 30910 nodes, 56429 edges; CH adds 50451 shortcuts (0.89 per edge)
- Queries: 500 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.22 s (witness limit 500, priority 2*ED + 1*CN + 1*level)
- Memory: graph arrays 1.1 MB, CH arrays 2.1 MB; Go heap 1.1 MB (graph) / 2.8 MB (graph + CH)
- Run at 2026-11-28T11:34:12Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 1.22 ms | 1.18 ms | 2.34 ms | 2.92 ms | 15448 | 27840 | 1.0x | 1.0x |
| ch | 14.5 µs | 14.3 µs | 23.1 µs | 43.1 µs | 78 | 278 | 84.1x | 198.6x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 15347 | 29243 | 30801 |
| ch | 78 | 123 | 156 |

**Snapping** (2000 random points in the bounding box): grid 3.7 µs, brute force 1.35 ms (362x); grid build 0.6 ms
