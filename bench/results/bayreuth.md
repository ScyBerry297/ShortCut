### Benchmark: North Bayreuth, Germany (OSM)

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 5423 nodes, 10880 edges; CH adds 9399 shortcuts (0.86 per edge)
- Queries: 1000 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.01 s (witness limit 500, priority 2*ED + 1*CN + 1*level)
- Memory: graph arrays 0.2 MB, CH arrays 0.4 MB; Go heap 0.2 MB (graph) / 0.5 MB (graph + CH)
- Run at 2026-11-28T12:28:25Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 127.2 µs | 123.7 µs | 247.2 µs | 264.9 µs | 2644 | 5361 | 1.0x | 1.0x |
| bidir | 94.4 µs | 75.6 µs | 223.0 µs | 244.0 µs | 1808 | 3702 | 1.3x | 1.5x |
| astar | 116.2 µs | 100.6 µs | 270.9 µs | 307.6 µs | 1979 | 4021 | 1.1x | 1.3x |
| ch | 6.4 µs | 5.8 µs | 10.1 µs | 25.3 µs | 26 | 52 | 19.9x | 103.6x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 2575 | 5095 | 5421 |
| bidir | 1529 | 4107 | 4499 |
| astar | 1746 | 4477 | 5421 |
| ch | 26 | 35 | 45 |

**Batch query scaling** (best of 3)

| Algorithm | Workers | Queries/s | Speed-up |
|---|---:|---:|---:|
| ch | 1 | 151525 | 1.00x |
| ch | 2 | 292664 | 1.93x |
| dijkstra | 1 | 8017 | 1.00x |
| dijkstra | 2 | 15270 | 1.90x |

**Snapping** (2000 random points in the bounding box): grid 5.0 µs, brute force 228.3 µs (46x); grid build 0.1 ms
