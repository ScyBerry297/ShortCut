### Benchmark: Synthetic 1M grid [prio-lazy]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 999544 nodes, 3456318 edges; CH adds 4210622 shortcuts (1.22 per edge)
- Queries: 300 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 32.06 s (witness limit 500, priority 1*ED + 1*CN + 1*level)
- Memory: graph arrays 47.6 MB, CH arrays 134.7 MB; Go heap 47.7 MB (graph) / 151.7 MB (graph + CH)
- Run at 2026-11-28T12:02:10Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 80.96 ms | 76.43 ms | 154.82 ms | 179.97 ms | 503425 | 1741923 | 1.0x | 1.0x |
| ch | 253.3 µs | 254.5 µs | 420.1 µs | 473.9 µs | 531 | 3790 | 319.6x | 948.8x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 508286 | 941258 | 995892 |
| ch | 545 | 726 | 803 |

**Snapping** (2000 random points in the bounding box): grid 3.4 µs, brute force 43.90 ms (12926x); grid build 25.2 ms
