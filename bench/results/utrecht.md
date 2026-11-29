### Benchmark: Utrecht, Netherlands (OSM)

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 30910 nodes, 56429 edges; CH adds 50451 shortcuts (0.89 per edge)
- Queries: 1000 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 0.21 s (witness limit 500, priority 2*ED + 1*CN + 1*level)
- Memory: graph arrays 1.1 MB, CH arrays 2.1 MB; Go heap 1.1 MB (graph) / 2.8 MB (graph + CH)
- Run at 2026-11-28T12:28:22Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 1.17 ms | 1.14 ms | 2.24 ms | 2.38 ms | 15513 | 27960 | 1.0x | 1.0x |
| bidir | 608.5 µs | 550.8 µs | 1.44 ms | 1.69 ms | 7362 | 13294 | 1.9x | 2.1x |
| astar | 987.1 µs | 825.1 µs | 2.45 ms | 3.02 ms | 9969 | 17844 | 1.2x | 1.6x |
| ch | 13.6 µs | 13.3 µs | 20.5 µs | 44.0 µs | 77 | 275 | 86.0x | 200.6x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 15452 | 29445 | 30880 |
| bidir | 6796 | 16686 | 22766 |
| astar | 8519 | 23861 | 30185 |
| ch | 78 | 121 | 156 |

**Batch query scaling** (best of 3)

| Algorithm | Workers | Queries/s | Speed-up |
|---|---:|---:|---:|
| ch | 1 | 69696 | 1.00x |
| ch | 2 | 145812 | 2.09x |
| dijkstra | 1 | 824 | 1.00x |
| dijkstra | 2 | 1634 | 1.98x |

**Snapping** (2000 random points in the bounding box): grid 3.8 µs, brute force 1.33 ms (355x); grid build 0.6 ms
