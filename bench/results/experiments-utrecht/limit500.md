### Benchmark: Utrecht [limit500]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 30910 nodes, 56429 edges; CH adds 54052 shortcuts (0.96 per edge)
- Queries: 500 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.28 s (witness limit 500, priority 1*ED + 1*CN + 1*level)
- Memory: graph arrays 1.1 MB, CH arrays 2.1 MB; Go heap 1.1 MB (graph) / 2.8 MB (graph + CH)
- Run at 2026-11-28T11:34:06Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 1.20 ms | 1.16 ms | 2.28 ms | 2.43 ms | 15448 | 27840 | 1.0x | 1.0x |
| ch | 16.4 µs | 15.3 µs | 27.1 µs | 51.7 µs | 76 | 330 | 73.3x | 203.6x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 15347 | 29243 | 30801 |
| ch | 78 | 117 | 150 |

**Snapping** (2000 random points in the bounding box): grid 3.9 µs, brute force 1.32 ms (338x); grid build 0.6 ms
