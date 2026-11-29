### Benchmark: Utrecht, Dijkstra-rank queries

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 30910 nodes, 56429 edges; CH adds 50451 shortcuts (0.89 per edge)
- Queries: 1100 rank pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.21 s (witness limit 500, priority 2*ED + 1*CN + 1*level)
- Memory: graph arrays 1.1 MB, CH arrays 2.1 MB; Go heap 1.1 MB (graph) / 2.8 MB (graph + CH)
- Run at 2026-11-28T12:24:30Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 216.0 µs | 25.0 µs | 1.25 ms | 1.32 ms | 2977 | 5371 | 1.0x | 1.0x |
| ch | 6.5 µs | 4.4 µs | 16.0 µs | 31.7 µs | 33 | 113 | 33.1x | 89.2x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 512 | 16384 | 16384 |
| ch | 25 | 86 | 125 |

**By Dijkstra rank** (target = 2^r-th node settled from the source; medians)

| r | Queries | Dijkstra | CH | Speed-up | Dijkstra settled | CH settled |
|---:|---:|---:|---:|---:|---:|---:|
| 4 | 100 | 1.1 µs | 1.6 µs | 0.7x | 16 | 8 |
| 5 | 100 | 1.5 µs | 1.7 µs | 0.9x | 32 | 11 |
| 6 | 100 | 2.7 µs | 2.1 µs | 1.3x | 64 | 13 |
| 7 | 100 | 5.3 µs | 2.6 µs | 2.0x | 128 | 17 |
| 8 | 100 | 11.2 µs | 3.5 µs | 3.2x | 256 | 21 |
| 9 | 100 | 24.9 µs | 4.1 µs | 6.1x | 512 | 26 |
| 10 | 100 | 56.0 µs | 5.7 µs | 9.8x | 1024 | 33 |
| 11 | 100 | 125.8 µs | 6.9 µs | 18.3x | 2048 | 40 |
| 12 | 100 | 277.1 µs | 8.8 µs | 31.5x | 4096 | 51 |
| 13 | 100 | 595.6 µs | 11.4 µs | 52.4x | 8192 | 65 |
| 14 | 100 | 1.26 ms | 14.7 µs | 85.7x | 16384 | 82 |

**Snapping** (2000 random points in the bounding box): grid 3.9 µs, brute force 1.30 ms (332x); grid build 0.6 ms
