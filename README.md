# Routing engine: Contraction Hierarchies from scratch in Go

A road-routing engine that loads OpenStreetMap data, answers shortest-travel-time queries with **Dijkstra, bidirectional Dijkstra, A\* and Contraction Hierarchies (CH)**, proves they all return identical distances, measures what CH costs and what it buys, and shows each algorithm's search frontier side by side in a web UI.

Everything algorithmic is implemented here: the OSM PBF decoder, graph storage, all four algorithms, CH preprocessing and queries, the spatial index, and the benchmark harness. The backend uses only the Go standard library.

![Dijkstra vs CH on Andorra: Dijkstra settles 15,174 nodes, CH settles 37, same 29.23 km route](docs/screenshot-dijkstra-vs-ch.png)

![Bidirectional Dijkstra mid-animation (forward search blue, backward orange) next to CH's sparse upward searches](docs/screenshot-bidir-vs-ch-animating.png)

## Results at a glance

Measured on a cloud VM (Intel Xeon @ 2.30 GHz, 2 vCPUs, 7.8 GB RAM, Linux, Go 1.24.7), 1000 random query pairs with seed 1, and every answer checked against Dijkstra during the run. Full tables are in [`bench/results/`](bench/results/).

| Graph | Nodes | Edges | CH preprocessing | Dijkstra mean | CH mean | CH speed-up | Nodes settled, Dijkstra → CH |
|---|---:|---:|---:|---:|---:|---:|---:|
| North Bayreuth, DE (OSM) | 5,423 | 10,880 | 0.01 s | 127.2 µs | 6.4 µs | 19.9× | 2,644 → 26 |
| Andorra (OSM, CI fixture) | 16,119 | 30,964 | 0.03 s | 389.3 µs | 14.0 µs | 27.9× | 8,053 → 31 |
| Utrecht, NL (OSM) | 30,910 | 56,429 | 0.21 s | 1.17 ms | 13.6 µs | 86.0× | 15,513 → 77 |
| **Synthetic road-like grid (not real data)** | 999,544 | 3,456,318 | 65.8 s | 74.00 ms | 121.3 µs | **610×** | 495,422 → 241 |
| same, CH with stall-on-demand | | | | 77.96 ms | 87.4 µs | **892×** | 495,422 → 164 |

**Data limitation:** the sandbox these numbers were produced in could not reach Geofabrik or BBBike. The real OSM extracts above (5k–31k road nodes) are the ones it could download. Scale was therefore tested on a clearly labelled synthetic 1M-node road-like grid (see [Benchmarks](#benchmark-methodology-and-results)). The headline ~1M-node real-data run is one command on a larger extract; see [Reproducing the headline benchmark](#reproducing-the-headline-benchmark).

---

## Contents

1. [Motivation](#motivation)
2. [How the algorithms work](#how-the-algorithms-work)
3. [Architecture and repository layout](#architecture-and-repository-layout)
4. [Getting started](#getting-started)
5. [Data](#data)
6. [API reference](#api-reference)
7. [Testing strategy](#testing-strategy)
8. [Benchmark methodology and results](#benchmark-methodology-and-results)
9. [CH experiments](#ch-experiments)
10. [Theory notes](#theory-notes)
11. [CI and Docker](#ci-and-docker)
12. [Design decisions and trade-offs](#design-decisions-and-trade-offs)
13. [Limitations](#limitations)
14. [References](#references)
15. [License and data attribution](#license-and-data-attribution)

---

## Motivation

Dijkstra's algorithm answers a point-to-point query on a city-sized road network in milliseconds, but it does so by exploring every node closer than the target. At country scale that is hundreds of thousands of nodes per query. Production engines (OSRM, GraphHopper, Valhalla) instead preprocess the graph once so that each query touches only a few hundred nodes. Contraction Hierarchies is the simplest of these techniques that is still used in practice.

This project implements CH from scratch, alongside the classical baselines, in order to:

- **prove correctness**: every algorithm is differentially tested against Dijkstra on random graphs, grid graphs and real OSM data;
- **measure honestly**: query time, search-space size, preprocessing time, memory and shortcut count, on recorded hardware with fixed seeds;
- **explain why**: experiments on node-ordering heuristics and witness-search limits, plus a comparison against graphs where CH is not supposed to work well.

## How the algorithms work

All graphs are directed, with weights in whole milliseconds of travel time (≥ 1 ms). Path lengths are summed in `uint64`.

### Dijkstra (`internal/algo/dijkstra.go`)

*Plain language:* grow a ball around the source in order of distance; when the target is popped, its distance is final.

*Formally:* maintain tentative distances `d(v)` and a min-priority queue keyed by `d`. Pop the minimum `u`, mark it settled, and relax each edge `(u,v)`: `d(v) ← min(d(v), d(u) + w(u,v))`. Non-negative weights make `d(u)` exact when `u` is popped. With a binary heap and lazy deletion this is `O(m log n)` in the worst case. Early exit stops at the target. This is the **oracle** that every other algorithm is tested against.

### Bidirectional Dijkstra (`internal/algo/bidir.go`)

*Plain language:* search forward from the source and backward from the target (on the reversed graph) at the same time, so that two balls of radius about d/2 meet instead of one ball of radius d growing.

*Formally:* alternate one settle step forward and one backward. Whenever a node is labelled by both sides, `μ ← min(μ, dF(v) + dB(v))`. **Stop when `topF + topB ≥ μ`**: any unexamined s–t path passes through a node unsettled on both sides and is therefore at least that long. Stopping at the first node settled by both sides is a classic bug, because that node need not lie on a shortest path. The worst case matches Dijkstra.

### A\* (`internal/algo/astar.go`)

*Plain language:* Dijkstra that prefers nodes pointing toward the target, guided by a lower bound on the remaining travel time.

*Formally:* order the queue by `d(v) + h(v)` with `h(v) = ⌊R · chord(v, t) / vmax⌋`. Here `chord` is the straight-line distance between the two points on the unit sphere, and `vmax = max over edges of haversine(u,v) / w(u,v)` is measured from the stored graph. Since chord ≤ arc ≤ `vmax · w` along any edge, and chord length obeys the triangle inequality, `h` is **consistent** (`h(u) ≤ w(u,v) + h(v)`). Flooring keeps that, because `w` is an integer. So A\* with early exit is exact. `TestHeuristicConsistent` checks the inequality on every edge of the real fixture. Using the *empirical* `vmax`, not a nominal speed, matters: rounding to whole milliseconds and `maxspeed` tags mean no constant chosen in advance is guaranteed to be an upper bound.

### Contraction Hierarchies (`internal/ch/`)

*Plain language:* rank the nodes from unimportant (a cul-de-sac) to important (a motorway junction). Remove them one by one in that order; whenever removing node `v` would break a shortest path `u → v → w`, add a **shortcut** edge `u → w` of the same length. At query time, search upward only (toward more important nodes) from both ends; the two searches meet near the top of the hierarchy after a few hundred steps.

*Formally:*

- **Contraction** of `v`: for every in-neighbour `u` and out-neighbour `w` (`u ≠ w`, both uncontracted), add `u → w` with weight `w(u,v) + w(v,w)` unless a *witness* path `u ⇝ w` avoiding `v` with length ≤ that sum exists. One bounded Dijkstra per in-neighbour finds witnesses for all out-neighbours at once. It stops when the queue minimum exceeds the largest candidate, or at a settle limit (default 500). Hitting the limit can only add an unnecessary shortcut, never a wrong one: a shortcut always has the length of a real path. A test with limits of 1 and 2 checks this.
- **Ordering**: a min-heap keyed by `(priority, nodeID)` with lazy updates. Pop `v`, recompute its priority, and contract it only if it is still the minimum. The priority is `2·ED + CN + level`, where ED (edge difference) is shortcuts added minus edges removed, CN counts already-contracted neighbours, and level is the depth below the node. These coefficients were chosen by [experiment](#ch-experiments).
- **Query structure**: two CSR arrays. The *up* CSR holds edges `u → v` with `rank(v) > rank(u)`. The *down* CSR holds, at node `y`, the edges `x → y` with `rank(x) > rank(y)`, so the backward search can climb from the target.
- **Query**: bidirectional Dijkstra over up edges (forward) and down entries (backward). Each direction stops when its own queue minimum is ≥ μ (the `topF + topB` rule is not valid on the upward subgraphs). Optional **stall-on-demand** skips relaxing a node `u` if a higher-ranked neighbour proves `d(u)` is not tight.
- **Path unpacking**: a shortcut `a → b` via `m` expands into `a → m` (a down entry at `m`) and `m → b` (an up edge at `m`), recursively, using an explicit stack.

### Supporting pieces

- **OSM ingestion** (`internal/osm`) uses a hand-written PBF reader (protobuf wire format + zlib; blocks decoded in parallel and delivered in file order). Two passes: first ways, then coordinates of only the referenced nodes. Then drivable filtering, one-way rules, `maxspeed` parsing, deduplication of parallel edges, and restriction to the **largest strongly connected component** (iterative Tarjan) so every query pair is mutually reachable.
- **Snapping** (`internal/spatial`) is a uniform grid over the nodes, queried in expanding square rings. The search stops once no unvisited cell can contain a closer node; the bound uses exact spherical distances to parallels and meridians, so the answer is exactly the nearest node, not an approximation.

## Architecture and repository layout

```mermaid
flowchart LR
  PBF[".osm.pbf extract"] --> OSM["internal/osm<br/>PBF reader, road rules,<br/>largest SCC"]
  OSM --> G["region.graph<br/>(CSR, RGPH v1)"]
  G --> CHP["internal/ch<br/>contraction"]
  CHP --> CHF["region.ch<br/>(up/down CSR, RGCH v1)<br/>+ region.ch.json"]
  G --> SRV["cmd/server"]
  CHF --> SRV
  SRV --> API["internal/api<br/>REST/JSON, router pools"]
  API --> ALG["internal/algo<br/>Dijkstra, bidir, A*"]
  API --> CHQ["internal/ch<br/>CH query + unpacking"]
  API --> SP["internal/spatial<br/>grid snapping"]
  WEB["web/ (Vite + React + MapLibre)"] -- "/api/compare" --> API
  G --> BENCH["cmd/bench, cmd/benchgate"]
  CHF --> BENCH
```

```
cmd/
  preprocess/   PBF -> .graph -> .ch (+ .ch.json stats sidecar)
  server/       HTTP server: API + optional static frontend, graceful shutdown
  bench/        full benchmark -> bench/results/*.json + *.md
  benchgate/    CI regression gate against bench/baseline.json
internal/
  geo/          haversine (one Earth model for the whole project)
  graph/        CSR graph, binary format, Reverse, SCC (iterative Tarjan), Induced subgraph
  osm/          PBF decoder, drivable/one-way/maxspeed rules, two-pass builder
  algo/         heap, workspace, Dijkstra, bidirectional, A*, batch queries, router pool
  ch/           contraction, query, stall-on-demand, unpacking, (de)serialisation, Verify
  spatial/      grid nearest-node index
  api/          handlers, validation, middleware (logging, recovery, gzip, CORS, SPA)
  bench/        query sets, timed runs with oracle checks, reports, machine detection
  testgraphs/   shared test graphs (random, grid, real fixture) and path validator
bench/          baseline.json, experiments.ps1/.sh, results/
testdata/       andorra.osm.pbf (565 KB real extract used by tests, CI and the gate)
web/            frontend
docs/           screenshots
```

## Getting started

Requirements: Go ≥ 1.24, Node 20.19+ or 22.12+ (required by Vite 8), npm. Commands are shown for **PowerShell** (Windows) and **bash** where they differ.

```powershell
# 1. Tests (Go commands are scoped to cmd/ and internal/ so they skip web/node_modules)
go test ./cmd/... ./internal/...

# 2. Build the routing files from the committed fixture
go run ./cmd/preprocess -in testdata/andorra.osm.pbf -out-graph data/andorra.graph -out-ch data/andorra.ch

# 3. Start the API server
go run ./cmd/server -graph data/andorra.graph -ch data/andorra.ch

# 4. In a second terminal: the frontend dev server (proxies /api to :8080)
cd web
npm install
npm run dev        # open http://localhost:5173
```

Production-style, as a single process on port 8080:

```powershell
cd web; npm run build; cd ..
go run ./cmd/server -graph data/andorra.graph -ch data/andorra.ch -static web/dist
```

```bash
(cd web && npm run build)
go run ./cmd/server -graph data/andorra.graph -ch data/andorra.ch -static web/dist
```

In the UI, click once for the start point (A) and again for the end point (B); a third click starts a new route. Markers can be dragged. The selects choose which two algorithms to compare. The frontier replays at a fixed rate of *nodes per second* on both maps, so an algorithm that settles 100× more nodes takes 100× longer to finish.

Contraction Hierarchies settle so few nodes that a frontier replay would be over instantly, so a CH map plays a paced **story** instead: (1) the two upward searches climb the hierarchy as trees, with dots that grow with junction importance and long straight lines where a shortcut skips over many roads; (2) they meet at a top-ranked junction; (3) the route is shown as the hierarchy sees it, a handful of junctions joined by shortcuts; (4) the shortcuts are unpacked level by level into real roads, with newly revealed junctions flashing white. The *Hierarchy story pace* slider, *Pause* and *Replay* control it. *Show junction importance* colours every junction by rank, and *Replay contraction order* removes junctions from least to most important, the order in which preprocessing contracts them.

Under each map, a panel shows the results, a plain-language description of the method, and a live log of what the method is doing for the chosen A and B. The log is computed from the real search data: for example how far Dijkstra's ripple has spread and how much of it lies behind A, how far apart the two bidirectional frontiers still are, or which rank of junction a CH search just climbed to and how far a shortcut jumped.

Useful flags: `preprocess -witness-limit -prio-ed -prio-cn -prio-level -recompute-neighbors -verify -from-graph -skip-ch -workers`; `server -addr -static -cors-origin -max-snap -pool -stall`. Run any command with `-h`.

## Data

The data is © OpenStreetMap contributors (ODbL). For a region of your own:

1. **Download.** [Geofabrik](https://download.geofabrik.de/) publishes extracts by region. For India, [download.geofabrik.de/asia/india.html](https://download.geofabrik.de/asia/india.html) currently lists six zones (Central, Eastern, North-Eastern, Northern, Southern, Western), each 91–518 MB. Copy the `.osm.pbf` link from that page. [BBBike extract](https://extract.bbbike.org/) cuts a custom rectangle or polygon (choose "Protocolbuffer (PBF)").
2. **Clip (optional).** Zone files are large; cut a bounding box with osmium. On Windows, osmium is easiest from WSL (`sudo apt install osmium-tool`) or conda (`conda install -c conda-forge osmium-tool`):
   ```bash
   osmium extract -b MIN_LON,MIN_LAT,MAX_LON,MAX_LAT zone-latest.osm.pbf -o region.osm.pbf
   ```
3. **Preprocess.**
   ```powershell
   go run ./cmd/preprocess -in region.osm.pbf -out-graph data/region.graph -out-ch data/region.ch
   ```
   The output reports ways kept, nodes referenced and missing, edges, components and the final node count. **Choose the region by that measured node count**: about 50k–200k nodes for development, about 1M or more for the headline benchmark. As a calibration point on the test VM, CH preprocessing took 65.8 s for a 1M-node graph.

The PBF reader supports zlib-compressed and uncompressed blocks, which is what Geofabrik, BBBike and osmium produce by default. If a file uses another block compression, the reader says so; recompress it with `osmium cat in.osm.pbf -o out.osm.pbf -f pbf,pbf_compression=zlib`.

### Road model

- Drivable `highway` values: motorway, trunk, primary, secondary, tertiary, unclassified, residential, living_street, service, and the `_link` roads of the first five. Excluded: `access=no|private` (unless `motor_vehicle=yes`), `motor_vehicle=no`, `service=parking_aisle|driveway`, `area=yes`.
- One-way: `oneway=yes|true|1` means forward, `-1` reverse, and `no|false|0` both ways. Without a tag, motorways, motorway links and roundabouts (`junction=roundabout|circular`) are one-way forward. Other values (for example `reversible`) fall back to these defaults.
- Speed: a parsable `maxspeed` (`50`, `50 km/h`, `30 mph`) wins. Otherwise the defaults in km/h (named constants in `internal/osm/tags.go`) are motorway 80, trunk 70, primary 60, secondary 50, tertiary 40, unclassified 40, residential 30, living_street 15, service 20, and `_link` roads 0.7 × their parent class.
- Weight: `max(1, round(length_m / (speed_kmh / 3.6) · 1000))` ms, with length by haversine (Earth radius 6371008.8 m).

## API reference

All responses are JSON. Errors have the form `{"error": "message"}` with **400** (bad parameters), **422** (point more than 2 km from the road network, or no route) or **500**. Responses are gzip-compressed when the client accepts it.

**`GET /healthz`** returns `200 ok` (text).

**`GET /api/info`**

```json
{"nodes": 16119, "edges": 30964, "shortcuts": 29091,
 "bbox": [42.43566, 1.419351, 42.634002, 1.733832],
 "algorithms": ["dijkstra", "bidir", "astar", "ch"]}
```

`bbox` is `[minLat, minLon, maxLat, maxLon]`.

**`GET /api/route?from=lat,lon&to=lat,lon&algo=ch&debug=0&settled_max=20000`**

| Parameter | Default | Meaning |
|---|---|---|
| `from`, `to` | required | `lat,lon` in degrees; lat ∈ [-90, 90], lon ∈ [-180, 180] |
| `algo` | `ch` | `dijkstra`, `bidir`, `astar` or `ch` |
| `debug` | `0` | `1` adds the search frontier |
| `settled_max` | `20000` | maximum frontier points returned (1–500000) |

Real response from the Andorra fixture (Andorra la Vella to Pas de la Casa; `path` has 1,013 points, `debug` 20 forward + 13 backward):

```json
{
  "algo": "ch",
  "found": true,
  "snapped": {
    "from": {"lat": 42.507751, "lon": 1.521011, "node": 2255, "offset_meters": 9.1},
    "to":   {"lat": 42.544114, "lon": 1.731412, "node": 980,  "offset_meters": 130.7}
  },
  "duration_seconds": 1735.509,
  "distance_meters": 32915.4,
  "path": [[42.507751, 1.521011], "..."],
  "stats": {"nodes_settled": 33, "edges_relaxed": 73, "query_micros": 86},
  "debug": {"forward": [[42.507751, 1.521011], "..."], "backward": [[42.544114, 1.731412], "..."], "total_settled": 33, "truncated": false}
}
```

- `path` holds the nodes of the original graph (CH shortcuts fully unpacked), with coordinates rounded to 6 decimals.
- `duration_seconds` is the shortest travel time; `distance_meters` is the haversine length of that path.
- `debug` is present only with `debug=1`. `forward` and `backward` are in **settle order** (`backward` is empty for one-directional algorithms). If `total_settled > settled_max`, both lists are subsampled evenly, keeping their order, `truncated` is `true`, and `total_settled` still reports the true count.
- `query_micros` measures the algorithm call, including path unpacking and frontier recording when `debug=1`.

**`GET /api/compare?from=…&to=…&algos=dijkstra,bidir,astar,ch&debug=1`** returns `{"results": [route, …]}` in the requested order (default: all four). Each element has the shape above. The UI uses this endpoint so it needs one request per route.

**CH trace (`debug.ch`).** For `algo=ch` with `debug=1`, `debug` also carries a `ch` object that explains the query step by step: `forward` and `backward` are the two upward searches as trees (each node has `lat`, `lon`, `parent` index or -1, `shortcut` flag, `rank` in [0,1) where 0.99 means top 1% of junctions, `dist_seconds`, `span_meters` to its parent, and `up_edges`/`up_shortcuts`), `meet` is where they met, and `stages` are the route unpacked one level at a time (`stages[0]` is the route as the hierarchy sees it, junctions joined by shortcuts; the last stage is the real route and equals `path`). It is omitted if a search settles more than 5,000 nodes (only possible on graphs that are not road networks) and for queries where source and target snap to the same node.

**`GET /api/hierarchy?max=20000`** returns the most important junctions as `{"nodes": [[lat, lon, rank], ...], "total_nodes", "min_rank"}`, ordered by increasing rank, at most `max` of them (1 to 50,000). The UI uses it for the importance overlay and the contraction replay.

Checks from PowerShell:

```powershell
Invoke-RestMethod http://localhost:8080/api/info
Invoke-RestMethod "http://localhost:8080/api/route?from=42.5078,1.5211&to=42.5440,1.7330&algo=ch" | Select-Object algo, duration_seconds, distance_meters, stats
(Invoke-RestMethod "http://localhost:8080/api/compare?from=42.5078,1.5211&to=42.5440,1.7330").results | Select-Object algo, duration_seconds
```

With bash: `curl -s 'localhost:8080/api/route?from=42.5078,1.5211&to=42.5440,1.7330' | jq '{algo, duration_seconds, stats}'`.

## Testing strategy

`go test -race ./cmd/... ./internal/...` runs everything; the `-race` run takes about 2 minutes on the test VM.

- **Differential testing (the core).** Every router (bidirectional, A\*, CH with and without stall-on-demand) is compared with Dijkstra on found/not-found, distance, and a *valid path whose edge weights sum to the distance*. Inputs: random digraphs (with self-loops, parallel edges and unreachable pairs), grids with unit weights (many ties) and random weights, and 2,000–3,000 random pairs on the real Andorra graph.
- **CH-specific tests.** Hand-built graphs with an exactly known shortcut set (path, diamond, star, existing-edge witness, parallel-edge replacement), using a forced contraction order. Witness limits of 1 and 2 still give exact distances. `Verify()` checks recursively that every shortcut weight equals the sum of its two child edges. Preprocessing twice yields identical arrays. Further tests cover serialisation round trips, rejection of corrupt files (bad magic or version, truncation, duplicate ranks, out-of-range targets, broken rank invariant), overflow detection, and mismatched `.graph`/`.ch` pairs.
- **OSM reader.** The committed extract is decoded and compared with checksums computed independently by **libosmium** (node and way counts, ID sums, coordinate sums, reference sums, tag counts). Further tests check identical output for 1 vs 8 decode workers, corrupt and truncated input, and table-driven tests for the drivable filter, one-way rules, maxspeed parsing and weights.
- **Graph package.** Tarjan's SCC is checked against brute-force mutual reachability on random graphs, and a 1,000,000-node cycle checks the iterative implementation cannot overflow the stack. `Reverse()` applied twice preserves the edge multiset.
- **Snapping.** The grid matches brute force on more than 10,000 points: inside the box, near it, anywhere on Earth, exactly on nodes, clustered data and high latitudes. A real bug was caught here: the stopping bound for points more than 90° of longitude away ignored routes over the pole.
- **API.** `httptest` covers every endpoint, every error path, agreement of all algorithms across 40 compare requests, debug truncation (the sample is an in-order subsequence of the full frontier), gzip, 64 concurrent compare requests under `-race`, static/SPA serving, CORS preflight and panic recovery.
- **Determinism.** Work counters are identical across runs, which is what makes the CI gate possible.

## Benchmark methodology and results

`cmd/bench` loads a `.graph`/`.ch` pair and generates (or loads) a seeded query set: uniform random pairs, or Dijkstra-rank pairs. Each algorithm gets a fresh router and 50 untimed warm-up queries, then times every query. **Each answer is compared with Dijkstra's during the run, and the benchmark aborts on any mismatch.** It reports mean/median/p95/p99 time, mean edges relaxed, the distribution of nodes settled, speed-up against Dijkstra, batch scaling, snapping time, memory, and machine information. Output goes to `bench/results/<name>.json` and `.md`.

```powershell
go run ./cmd/bench -graph data/region.graph -ch data/region.ch -region "My region" -n 1000
go run ./cmd/bench -graph data/region.graph -ch data/region.ch -region "My region" -kind rank -algos dijkstra,ch
go run ./cmd/bench ... -stall          # CH with stall-on-demand
```

Standard Go benchmarks are also available for `benchstat`. `benchstat` comes from `golang.org/x/perf/cmd/benchstat`; install it with `go install golang.org/x/perf/cmd/benchstat@latest`:

```powershell
go test -run '^$' -bench . -count 10 ./internal/algo/ ./internal/ch/ ./internal/spatial/ > new.txt
benchstat new.txt
```

All numbers below come from the same 2-vCPU VM (Intel Xeon @ 2.30 GHz, 7.8 GB RAM, Linux, Go 1.24.7). Shared cloud vCPUs add timing noise of a few percent; the counters (nodes settled, edges relaxed, shortcuts) are exact and deterministic.

### Synthetic 1M-node graph

This is a 1000×1000 grid with ~100 m spacing and jittered coordinates. Every 10th line is a 60 km/h arterial and every 50th a 100 km/h highway; other roads are 30 km/h, and 15% of local segments were removed. After restricting to the largest SCC it has 999,544 nodes and 3,456,318 edges. **It is not real data.** It approximates the hierarchy of a road network, so it is useful for scale, but it is more regular than a real city. 1000 random queries, seed 1 ([full report](bench/results/synthetic-1m.md)).

| Algorithm | Mean | Median | p95 | p99 | Mean settled | Mean relaxed | Speed-up (time) |
|---|---:|---:|---:|---:|---:|---:|---:|
| Dijkstra | 74.00 ms | 71.83 ms | 145.22 ms | 160.55 ms | 495,422 | 1,714,250 | 1.0× |
| Bidirectional | 64.87 ms | 53.62 ms | 161.39 ms | 188.79 ms | 326,038 | 1,128,875 | 1.1× |
| A\* | 34.33 ms | 18.72 ms | 119.30 ms | 175.31 ms | 154,435 | 535,160 | 2.2× |
| CH | 121.3 µs | 111.0 µs | 225.7 µs | 311.2 µs | 241 | 988 | **610×** |
| CH + stall-on-demand ([report](bench/results/synthetic-1m-stall.md)) | 87.4 µs | 80.1 µs | 166.4 µs | 222.5 µs | 164 | 461 | **892×** |

Search space: Dijkstra's median is 486,116 settled nodes (max 997,687); CH's median is 242 (p95 338, **max 432**).

Preprocessing and memory: CH preprocessing took 65.8 s and added 3,190,254 shortcuts (0.92 per original edge). The graph arrays take 47.6 MB and the CH arrays 118.3 MB. The measured Go heap is 47.7 MB with the graph loaded and 139.5 MB with graph + CH. The `.ch` file is 91.8 MB. The CH costs about 2.5× the graph's memory and buys a ~600–900× faster query.

**Dijkstra rank** ([report](bench/results/synthetic-1m-rank.md)): each target is the 2^r-th node settled by Dijkstra from its source; 30 sources per rank; medians shown.

| r | Dijkstra settled (2^r) | Dijkstra | CH | Speed-up | CH settled |
|---:|---:|---:|---:|---:|---:|
| 4 | 16 | 3.3 µs | 5.3 µs | 0.6× | 12 |
| 6 | 64 | 4.7 µs | 5.7 µs | 0.8× | 22 |
| 7 | 128 | 9.8 µs | 7.5 µs | 1.3× | 27 |
| 8 | 256 | 18.4 µs | 8.1 µs | 2.3× | 35 |
| 10 | 1,024 | 83.9 µs | 14.1 µs | 6.0× | 58 |
| 12 | 4,096 | 394.5 µs | 22.9 µs | 17.2× | 86 |
| 14 | 16,384 | 1.73 ms | 39.5 µs | 43.9× | 118 |
| 16 | 65,536 | 8.11 ms | 56.5 µs | 143.6× | 164 |
| 18 | 262,144 | 37.19 ms | 101.3 µs | 367.2× | 222 |
| 19 | 524,288 | 81.29 ms | 127.1 µs | 639.7× | 257 |

CH is *slower* than Dijkstra for the very shortest queries (r ≤ 6) because of its fixed per-query cost: two queues and path unpacking. It breaks even around r = 7 and reaches **640× at r = 19**. From r = 4 to 19, Dijkstra's work grows 32,768-fold while CH's search space grows from 12 to 257 nodes: roughly logarithmic against linear. Utrecht shows the same shape at smaller scale ([report](bench/results/utrecht-rank.md)): 0.7× at r = 4, 85.7× at r = 14.

### Real OSM extracts

1000 random queries, seed 1. Full reports: [Andorra](bench/results/andorra.md), [Utrecht](bench/results/utrecht.md), [North Bayreuth](bench/results/bayreuth.md).

| Region | Algorithm | Mean | p99 | Mean settled | Speed-up (time) | Fewer settled |
|---|---|---:|---:|---:|---:|---:|
| Utrecht (30,910 nodes) | Dijkstra | 1.17 ms | 2.38 ms | 15,513 | 1.0× | 1.0× |
| | Bidirectional | 608.5 µs | 1.69 ms | 7,362 | 1.9× | 2.1× |
| | A\* | 987.1 µs | 3.02 ms | 9,969 | 1.2× | 1.6× |
| | CH | 13.6 µs | 44.0 µs | 77 | **86.0×** | 200.6× |
| Andorra (16,119 nodes) | Dijkstra | 389.3 µs | 915.1 µs | 8,053 | 1.0× | 1.0× |
| | Bidirectional | 212.2 µs | 424.2 µs | 4,478 | 1.8× | 1.8× |
| | A\* | 316.6 µs | 850.7 µs | 5,437 | 1.2× | 1.5× |
| | CH | 14.0 µs | 48.9 µs | 31 | **27.9×** | 262.3× |
| North Bayreuth (5,423 nodes) | Dijkstra | 127.2 µs | 264.9 µs | 2,644 | 1.0× | 1.0× |
| | CH | 6.4 µs | 25.3 µs | 26 | **19.9×** | 103.6× |

On graphs this small, CH saves 100–260× in nodes settled but "only" 20–86× in time. A CH query has a fixed cost (two queues, path unpacking) that a short Dijkstra query does not, and the speed-up grows with graph size, as both the rank table and the 1M-node result show. On Utrecht, stall-on-demand reduced settled nodes from 77 to 68 but did not reduce time (16.0 µs vs 13.6 µs; [report](bench/results/utrecht-stall.md)). Stall checks only pay off when search spaces are larger, as on the 1M graph.

### Other measurements

- **Heap** (`BenchmarkHeapTyped` vs `BenchmarkHeapContainer`, 100k pushes with interleaved pops, 3 runs each): the typed heap took 10.3 ms with 0 allocations; `container/heap` took 21.6–22.4 ms with 200,000 allocations. The typed heap is **~2.1× faster** because it avoids interface boxing and indirect `Less`/`Swap` calls.
- **A\* heuristic (profile-driven optimisation).** The first A\* used haversine for `h`. It was *slower* than Dijkstra on real data (614 µs vs 370 µs per query in `BenchmarkAStar`) despite settling fewer nodes. A CPU profile showed **71% of A\* time in `sin`/`asin`/`atan`/`cos`**. Switching to the chord distance between precomputed unit-sphere coordinates (still consistent; see A\* above) brought it to **327 µs (1.9× faster)** with the same settled-node count. On road networks A\* still gains little: about 1.2× on the real extracts and 2.2× on the synthetic grid. The straight-line bound is weak when the network detours around mountains (Andorra) or when travel time, not distance, is minimised.
- **Batch queries** (`algo.BatchQuery`, one workspace per goroutine, shared read-only graph): with 2 workers CH throughput scaled 1.83× (Andorra), 2.09× (Utrecht) and 1.86× (synthetic 1M; an earlier run of the same command measured 2.32×, so treat values above 2× as shared-VM noise). Dijkstra scaled 1.90–2.06×. This is near-linear, as expected for read-only data on 2 cores; scaling beyond 2 cores was not measurable on this machine.
- **Snapping** (grid vs brute force, 2000 random points in the bounding box): on the synthetic 1M graph, **3.0 µs vs 42.1 ms**; on Utrecht 3.9 µs vs 1.30 ms. On Andorra the grid query is slower (19.4 µs) because most of the bounding box is roadless mountain, so a typical query point needs many rings before it reaches a road.

### Reproducing the headline benchmark

On your own machine, with a real extract of about 1M nodes:

```powershell
go run ./cmd/preprocess -in region.osm.pbf -out-graph data/region.graph -out-ch data/region.ch
go run ./cmd/bench -graph data/region.graph -ch data/region.ch -region "Region name (Geofabrik, date)" -n 1000 -out-json bench/results/region.json -out-md bench/results/region.md
go run ./cmd/bench -graph data/region.graph -ch data/region.ch -region "Region name, stall" -n 1000 -algos dijkstra,ch -stall -scaling-queries 0 -out-json bench/results/region-stall.json -out-md bench/results/region-stall.md
.\bench\experiments.ps1 -Graph data\region.graph -Region "Region name" -Queries 300
```

`cmd/bench` detects CPU and RAM through PowerShell on Windows; override with `-cpu` and `-ram-gb` if needed.

## CH experiments

Each variant re-runs preprocessing and benchmarks Dijkstra against CH on the same saved 300-query set (`bench/experiments.ps1` / `.sh`; per-variant reports in [`bench/results/experiments-synth/`](bench/results/experiments-synth/) and [`experiments-utrecht/`](bench/results/experiments-utrecht/)).

**Synthetic 1M-node graph** (Dijkstra mean: 503,425 settled):

| Variant | Preprocess | Shortcuts / edge | Witness-limit hits | CH mean settled | CH p95 settled | CH mean time |
|---|---:|---:|---:|---:|---:|---:|
| witness limit 50 (ED+CN+level) | 58.2 s | 1.07 | 793,555 | 538 | 781 | 253 µs |
| witness limit 500 (ED+CN+level) | 84.5 s | 1.05 | 978 | 423 | 610 | 205 µs |
| witness limit 5000 (ED+CN+level) | 84.2 s | 1.05 | 0 | 423 | 610 | 186 µs |
| priority ED only | 888.1 s | 1.01 | 580,085 | 18,265 | 51,486 | 3,654 µs |
| priority ED + CN | 76.4 s | 0.98 | 3,613 | 505 | 748 | 234 µs |
| priority ED + CN + level | 82.8 s | 1.05 | 978 | 423 | 610 | 174 µs |
| **priority 2·ED + CN + level (default)** | **66.7 s** | **0.92** | 2,569 | **242** | **338** | **154 µs** |
| ED + CN + level, no neighbour recompute | 32.1 s | 1.22 | 147 | 531 | 726 | 253 µs |

**Utrecht (30,910 nodes; Dijkstra mean: 15,448 settled)**: every variant settles 76–79 nodes on average except ED-only (150). The default has the fewest shortcuts (0.89 per edge) and the fastest mean query (14.5 µs). On a graph this small, preprocessing takes 0.14–0.59 s in every variant.

Conclusions, drawn from the data:

1. **The contracted-neighbours term is essential.** ED alone took 13× longer to preprocess than the default and produced queries that settle **75× more nodes**. Without CN, contraction eats one region at a time and leaves a deep, unbalanced hierarchy. CN spreads contraction uniformly.
2. **Weighting edge difference ×2 helped on every metric** at 1M nodes, compared with ED+CN+level: 12% fewer shortcuts, 43% fewer settled nodes, faster queries (154 µs against 174–205 µs for the two ED+CN+level runs) and 19% faster preprocessing. This is why it is the default.
3. **Witness limit:** 50 cuts preprocessing by 31% but adds shortcuts and makes queries 27% larger. Going from 500 to 5000 changed **nothing**: an identical shortcut count, only 978 limit hits out of 3.5M searches at 500. So 500 is past the point of diminishing returns for this graph.
4. **Lazy updates** (no neighbour recompute) cut preprocessing time by 61% but cost 16% more shortcuts and 26% larger searches. That is a reasonable trade when preprocessing speed matters more than query speed.

Rows run with the same configuration (witness 500 and ED+CN+level) measured 82.8–84.5 s in different runs, so preprocessing times carry about ±2% noise. Counts are exact. The default's preprocessing time in the headline table (65.8 s) is from a separate clean run.

**CH on graphs that are not road networks** ([table](bench/results/graph-types.md)), 300 random queries per row, default parameters:

| Graph | Nodes | Shortcuts / edge | CH preprocess | Dijkstra settled | CH settled | Fewer settled |
|---|---:|---:|---:|---:|---:|---:|
| Andorra (real roads) | 16,119 | 0.94 | 0.03 s | 8,006 | 31 | 262× |
| Utrecht (real roads) | 30,910 | 0.89 | 0.24 s | 15,221 | 78 | 194× |
| Grid 176×176, random weights | 30,976 | 1.47 | 11.11 s | 15,523 | 540 | 29× |
| Random digraph n=1000, m=3n | 892 | 2.73 | 1.96 s | 455 | 98 | 4.7× |
| Random digraph n=2000, m=3n | 1,743 | 3.44 | 11.83 s | 877 | 165 | 5.3× |
| Random digraph n=4000, m=3n | 3,549 | 5.32 | 98.91 s | 1,710 | 298 | 5.7× |

On random digraphs, preprocessing time grows about **8× per doubling of n**, and shortcuts per edge keep rising: the remaining core becomes dense. The query only saves about 5×. A 3,549-node random graph took 400× longer to preprocess than the 30,910-node Utrecht graph. (An n=8000 run and an earlier n=31,000 run, the latter with the older ED+CN+level priority, were stopped unfinished after several minutes and after more than 20 minutes respectively.) Distances were still exact on every graph type; CH is correct everywhere and *fast* only on hierarchical graphs.

## Theory notes

**Why CH answers are exact.** Contracting `v` adds a shortcut `u → w` exactly when no path of length ≤ `w(u,v) + w(v,w)` avoids `v`. Distances among the remaining nodes are therefore unchanged after every contraction step (by induction over the order). Consider a shortest s–t path in the original graph, and let `x` be its highest-ranked node. Every maximal stretch of the path between two nodes of higher rank than everything inside it is bridged by a shortcut (or a witness path of equal length) at the moment its last interior node is contracted. Repeating this gives an equally long s–t path in the final edge set that only goes **up** in rank from `s` to `x` and only **down** from `x` to `t`. The forward search explores all upward paths from `s`, and the backward search all upward paths from `t` in the reversed graph. Both reach `x` with exact distances, so `μ` ends at the true distance. The stopping rule (each side stops at queue minimum ≥ μ) never discards a shorter meeting point. Stall-on-demand only skips nodes whose label is provably not tight, which preserves this argument.

**Why ordering is heuristic.** Finding a contraction order that minimises the number of shortcuts is NP-hard (Bauer et al., 2010). Every practical ordering is therefore a heuristic, and its quality has to be shown empirically. The experiments above show how much it matters: the same algorithm with a bad priority (ED only) is 75× slower at query time.

**Why road networks suit CH.** Long shortest paths in road networks funnel through a small set of important nodes: motorway junctions and bridges. Abraham, Fiat, Goldberg and Werneck formalised this as *low highway dimension* `h`, and proved that for graphs with highway dimension `h` and diameter `D`, a CH built with a suitable (not the heuristic) ordering answers queries in `O((h log D)²)` time. Random sparse graphs have no such small hitting sets, so the remaining core fills with shortcuts. The [graph-type table](#ch-experiments) shows this empirically: 262× fewer settled nodes on Andorra, 29× on a weighted grid, about 5× on random digraphs, with superlinear preprocessing growth.

**The trade-off, measured.** On the 1M-node synthetic graph, CH costs 65.8 s of preprocessing once and +118 MB of arrays (2.5× the graph's 47.6 MB). It buys mean queries 610× faster (892× with stall-on-demand), with a worst observed search of 432 settled nodes instead of up to 997,687.

**Complexity, stated carefully.**

- Dijkstra, bidirectional Dijkstra and A\* with a consistent heuristic: `O(m log n)` worst case with the binary heap and lazy deletion (at most `m` heap entries). Bidirectional search and A\* improve the observed search space, not the worst case.
- CH preprocessing with heuristic ordering has **no useful proven bound**. In the worst case, shortcuts can make the graph quadratic. The observed cost on road graphs was 0.03 s for 16k nodes, 0.21 s for 31k and 65.8 s for 1M. That growth is superlinear but practical; on random digraphs it was roughly cubic over the sizes tried.
- A CH query is at most a Dijkstra on the upward graph, so it inherits the same `O(m⁺ log n)` worst case. The polylogarithmic bound above applies only to orderings built for low highway dimension, not to this heuristic one. The observed maximum on the 1M-node graph was 432 settled nodes.
- Grid snapping: `O(n)` in the worst case (all nodes in a single cell). It visits `O(1)` cells in expectation when nodes are spread evenly at the cell scale.
- PBF parsing, edge building and SCC: linear in the input, apart from the `O(k log k)` sort and deduplication of node references and edges.

## CI and Docker

`.github/workflows/ci.yml` runs four jobs on every push and pull request:

1. **go**: `gofmt -l cmd internal` must print nothing, then `go vet` and `go test -race`.
2. **benchgate**: `go run ./cmd/benchgate` builds the graph and CH from `testdata/andorra.osm.pbf`, runs 500 seeded queries with all algorithms, and compares against [`bench/baseline.json`](bench/baseline.json). The build **fails** if mean nodes settled, mean edges relaxed or the CH shortcut count regress by more than 5%, or if any distance differs from Dijkstra. Mean time is compared with a 50% tolerance and only warns, because shared runners are noisy. The gated counters are deterministic, so a regression always comes from the code, not the machine. After an intentional change, regenerate and commit the baseline:
   ```powershell
   go run ./cmd/benchgate -update-baseline
   ```
3. **web**: `npm ci`, `npm run lint` (ESLint), `npm run build` (type-check + Vite).
4. **docker**: `docker build`.

**Docker.** The multi-stage `Dockerfile` builds the frontend (Node 22), static Go binaries (`CGO_ENABLED=0`), and a distroless runtime image that runs as a non-root user. Graph files are not baked in; mount them at `/data`. The default command expects `/data/region.graph` and `/data/region.ch`.

```powershell
docker build -t routing-engine .
docker run --rm -p 8080:8080 -v "${PWD}\data:/data" routing-engine
# other file names: pass all server flags explicitly
docker run --rm -p 8080:8080 -v "${PWD}\data:/data" routing-engine -graph /data/andorra.graph -ch /data/andorra.ch -static /app/web
```

```bash
docker run --rm -p 8080:8080 -v "$PWD/data:/data" routing-engine
```

`docker compose up --build` does the same using `docker-compose.yml`. The image also contains `/app/preprocess` (`--entrypoint /app/preprocess`).

## Design decisions and trade-offs

The backend is **Go end to end**, with no C++ or cgo. Preprocessing, queries and the API run in one language and one process, and every speed comparison is Go against Go, so the ratios measure the algorithms rather than the languages. The algorithms are **written from scratch**, with no routing or CH library, because the algorithms are the project.

The graph uses **compressed sparse row (CSR)** storage: three flat arrays instead of per-node slices. It is cache-friendly, it is how production engines store graphs, and it keeps the benchmark honest, since a pointer-heavy baseline would make CH look better than it is. The same layout is used for CH's up and down graphs.

The OSM reader is **hand-written instead of `paulmach/osm`**. The project spec allowed an alternative reader if justified. The subset needed is small: length-prefixed blobs, zlib, a handful of protobuf fields. Writing it removes every third-party Go dependency (the module has no `require` lines), decodes only what routing needs, and could be validated against libosmium. It also sidestepped the build environment, which could not reach the Go module proxy.

**Allocation discipline.** Each router owns a `Workspace` whose O(n) arrays are reset in O(1) with version stamps, and the heap is a typed binary heap with lazy deletion. A CH query that settles 200 nodes on a 1M-node graph must not touch 1M array slots. The server's router **pools are bounded** (one router per CPU by default), because each workspace is about 32 bytes per node per search direction (≈64 MB for a bidirectional router on 1M nodes). An unbounded pool could exhaust memory under a burst of requests.

The API is **REST/JSON, not gRPC**, because its only client is a browser and there is no internal service boundary. Debug frontiers can hold tens of thousands of coordinates, so they are capped (`settled_max`), subsampled in order, and gzip-compressed.

The frontend is **Vite + React + TypeScript + MapLibre, not Next.js**: a single-page map app needs no server rendering, SEO or multi-page routing. The map uses **no external tiles**, because the public OpenStreetMap tile servers do not permit app-embedded use and the dense frontier draws the road network anyway. Frontier playback changes only a layer filter per animation frame, never the source data.

**Determinism.** Priority-queue ties are broken by node ID, there is no map iteration in the algorithms, RNGs are seeded, and PBF blocks are delivered in file order. This is what makes the CI gate's exact counters possible.

**Honest reporting.** Every number in this README comes from a file in `bench/results/`, produced by a run that checked all answers against Dijkstra. The machine is recorded. Synthetic data is labelled as such, and the real extracts that could be used are smaller than the target.

There is **no GPU**: CH queries are tiny and branchy, and transferring a few hundred settled nodes would cost more than computing them.

## Limitations

- **Out of scope by design:** turn restrictions and turn costs, live traffic, non-driving profiles (walking, cycling), multi-modal routing, `oneway:conditional` and other conditional tags, and `reversible`/`alternating` one-ways (they get the default rule).
- **Snapping goes to the nearest *node*,** not to the nearest point on an edge, so a click mid-block snaps to an intersection or shape point. Points more than 2 km from any node are rejected (`-max-snap`). Regions crossing the ±180° meridian are not supported by the grid's bound.
- **Node ordering is heuristic.** The defaults were tuned on the graphs above; another region may prefer other coefficients (run `bench/experiments.ps1`).
- **CH is road-network specific in its speed,** though not in its correctness. It is exact on any graph but degrades sharply on non-hierarchical graphs (see the graph-type table).
- **Scale evidence:** the real extracts tested here have at most 31k road nodes. The 1M-node figures are from a synthetic grid, which is more regular than a real network. A real ~1M-node run is pending (see [Reproducing the headline benchmark](#reproducing-the-headline-benchmark)).
- **Speeds are defaults per road class** unless `maxspeed` is tagged. They are typical speeds, not legal limits or observed traffic, so travel times are estimates.
- The graph keeps every way node (degree-2 chains are not simplified). This preserves route geometry but makes graphs larger than they need to be for routing alone.
- The PBF reader supports zlib and uncompressed blocks only, and ignores historical/metadata features.

## References

- E. W. Dijkstra. *A note on two problems in connexion with graphs.* Numerische Mathematik 1, 1959.
- P. E. Hart, N. J. Nilsson, B. Raphael. *A formal basis for the heuristic determination of minimum cost paths.* IEEE Trans. Systems Science and Cybernetics 4(2), 1968.
- R. Tarjan. *Depth-first search and linear graph algorithms.* SIAM J. Computing 1(2), 1972.
- R. Geisberger, P. Sanders, D. Schultes, D. Delling. *Contraction Hierarchies: Faster and Simpler Hierarchical Routing in Road Networks.* WEA 2008, LNCS 5038.
- R. Geisberger, P. Sanders, D. Schultes, C. Vetter. *Exact Routing in Large Road Networks Using Contraction Hierarchies.* Transportation Science 46(3), 2012.
- I. Abraham, A. Fiat, A. V. Goldberg, R. F. Werneck. *Highway Dimension, Shortest Paths, and Provably Efficient Algorithms.* SODA 2010.
- R. Bauer, T. Columbus, B. Katz, M. Krug, D. Wagner. *Preprocessing Speed-Up Techniques Is Hard.* CIAC 2010.
- A. V. Goldberg, C. Harrelson. *Computing the Shortest Path: A\* Search Meets Graph Theory.* SODA 2005 (ALT, a possible extension).
- H. Bast, D. Delling, A. Goldberg, M. Müller-Hannemann, T. Pajor, P. Sanders, D. Wagner, R. F. Werneck. *Route Planning in Transportation Networks.* In: Algorithm Engineering, LNCS 9220, 2016.
- OpenStreetMap wiki: [PBF Format](https://wiki.openstreetmap.org/wiki/PBF_Format), [Key:highway](https://wiki.openstreetmap.org/wiki/Key:highway), [Key:oneway](https://wiki.openstreetmap.org/wiki/Key:oneway), [Key:maxspeed](https://wiki.openstreetmap.org/wiki/Key:maxspeed).

## License and data attribution

The code is under the MIT License (see `LICENSE`). Map data © **OpenStreetMap contributors**, available under the [Open Database License (ODbL)](https://opendatacommons.org/licenses/odbl/). The committed fixture `testdata/andorra.osm.pbf` is an OSM extract taken from the GraphHopper repository's test files; benchmark extracts came from the GraphHopper (North Bayreuth, converted from `.osm.gz` to PBF with pyosmium) and Valhalla (Utrecht) test files. All are ODbL OSM data.
