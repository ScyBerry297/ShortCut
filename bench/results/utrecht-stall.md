### Benchmark: Utrecht, stall-on-demand

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 30910 nodes, 56429 edges; CH adds 50451 shortcuts (0.89 per edge)
- Queries: 1000 random pairs, seed 1; CH stall-on-demand: true
- CH preprocessing: 0.21 s (witness limit 500, priority 2*ED + 1*CN + 1*level)
- Memory: graph arrays 1.1 MB, CH arrays 2.1 MB; Go heap 1.1 MB (graph) / 2.8 MB (graph + CH)
- Run at 2026-11-28T12:24:33Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 1.20 ms | 1.17 ms | 2.29 ms | 2.49 ms | 15513 | 27960 | 1.0x | 1.0x |
| ch | 16.0 µs | 14.8 µs | 24.8 µs | 56.6 µs | 68 | 197 | 75.3x | 226.9x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 15452 | 29445 | 30880 |
| ch | 70 | 103 | 123 |

**Snapping** (2000 random points in the bounding box): grid 4.0 µs, brute force 1.33 ms (331x); grid build 0.6 ms
