### Benchmark: Synthetic 1M grid [limit50]

- Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 2 logical cores, 7.8 GB RAM, linux/amd64, go1.24.7
- Graph: 999544 nodes, 3456318 edges; CH adds 3702236 shortcuts (1.07 per edge)
- Queries: 300 random pairs, seed 1; CH stall-on-demand: false
- CH preprocessing: 58.18 s (witness limit 50, priority 1*ED + 1*CN + 1*level)
- Memory: graph arrays 47.6 MB, CH arrays 126.5 MB; Go heap 47.7 MB (graph) / 145.6 MB (graph + CH)
- Run at 2026-11-28T11:35:46Z

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| dijkstra | 77.54 ms | 75.72 ms | 152.40 ms | 177.83 ms | 503425 | 1741923 | 1.0x | 1.0x |
| ch | 253.3 µs | 246.4 µs | 443.0 µs | 542.4 µs | 538 | 4710 | 306.1x | 935.0x |

**Search space** (nodes settled per query)

| Algorithm | Median | p95 | Max |
|---|---:|---:|---:|
| dijkstra | 508286 | 941258 | 995892 |
| ch | 550 | 781 | 861 |

**Snapping** (2000 random points in the bounding box): grid 2.9 µs, brute force 43.10 ms (14713x); grid build 22.9 ms
