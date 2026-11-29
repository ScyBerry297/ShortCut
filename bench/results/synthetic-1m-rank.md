### Benchmark: Synthetic 1M grid, Dijkstra-rank queries

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 999544 nodes, 3456318 edges; CH adds 3190254 shortcuts (0.92 per edge)
- Queries: 480 rank pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 65.82 s (witness limit 500, priority 2*ED + 1*CN + 1*level)
- Memory: graph arrays 47.6 MB, CH arrays 118.3 MB; Go heap 47.7 MB (graph) / 139.5 MB (graph + CH)
- Run at 2026-11-28T12:23:59Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 9.79 ms | 296.6 µs | 77.36 ms | 96.79 ms | 65535 | 226885 | 1.0x | 1.0x |
| ch | 38.2 µs | 22.9 µs | 128.7 µs | 167.0 µs | 98 | 366 | 256.4x | 671.9x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 2048 | 524288 | 524288 |
| ch | 78 | 254 | 350 |

**By Dijkstra rank** (target = 2^r-th node settled from the source; medians)

| r | Queries | Dijkstra | CH | Speed-up | Dijkstra settled | CH settled |
|---:|---:|---:|---:|---:|---:|---:|
| 4 | 30 | 3.3 µs | 5.3 µs | 0.6x | 16 | 12 |
| 5 | 30 | 3.1 µs | 4.1 µs | 0.8x | 32 | 15 |
| 6 | 30 | 4.7 µs | 5.7 µs | 0.8x | 64 | 22 |
| 7 | 30 | 9.8 µs | 7.5 µs | 1.3x | 128 | 27 |
| 8 | 30 | 18.4 µs | 8.1 µs | 2.3x | 256 | 35 |
| 9 | 30 | 41.4 µs | 12.5 µs | 3.3x | 512 | 46 |
| 10 | 30 | 83.9 µs | 14.1 µs | 6.0x | 1024 | 58 |
| 11 | 30 | 186.9 µs | 20.0 µs | 9.4x | 2048 | 74 |
| 12 | 30 | 394.5 µs | 22.9 µs | 17.2x | 4096 | 86 |
| 13 | 30 | 825.2 µs | 31.1 µs | 26.5x | 8192 | 101 |
| 14 | 30 | 1.73 ms | 39.5 µs | 43.9x | 16384 | 118 |
| 15 | 30 | 3.71 ms | 42.3 µs | 87.7x | 32768 | 134 |
| 16 | 30 | 8.11 ms | 56.5 µs | 143.6x | 65536 | 164 |
| 17 | 30 | 17.34 ms | 65.1 µs | 266.2x | 131072 | 189 |
| 18 | 30 | 37.19 ms | 101.3 µs | 367.2x | 262144 | 222 |
| 19 | 30 | 81.29 ms | 127.1 µs | 639.7x | 524288 | 257 |

**Snapping** (2000 random points in the bounding box): grid 3.3 µs, brute force 42.05 ms (12875x); grid build 21.4 ms
