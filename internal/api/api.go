// Package api serves the routing engine over HTTP/JSON.
//
// Endpoints (see the README for the full reference):
//
//	GET /healthz
//	GET /api/info
//	GET /api/route?from=lat,lon&to=lat,lon&algo=ch&debug=0&settled_max=20000
//	GET /api/compare?from=lat,lon&to=lat,lon&algos=dijkstra,bidir,astar,ch&debug=1
//	GET /api/hierarchy?max=20000
//
// The graph, hierarchy and spatial index are read-only and shared; each
// algorithm has a bounded pool of routers (each with its own workspace), so
// handlers are safe under concurrent requests.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/ScyBerry297/routing-engine/internal/algo"
	"github.com/ScyBerry297/routing-engine/internal/ch"
	"github.com/ScyBerry297/routing-engine/internal/geo"
	"github.com/ScyBerry297/routing-engine/internal/graph"
	"github.com/ScyBerry297/routing-engine/internal/spatial"
)

// Algorithms lists the supported algorithm names in their default order.
var Algorithms = []string{"dijkstra", "bidir", "astar", "ch"}

// Limits on request parameters.
const (
	DefaultSettledMax = 20000
	MaxSettledMax     = 500000
	DefaultMaxSnap    = 2000.0 // meters

	// A CH search normally settles tens or hundreds of nodes. If a trace would
	// list more than this many nodes (possible on non-road graphs), the
	// tree view is omitted and only the flat settled lists are returned.
	maxTraceNodes = 5000
	// Cap on the total coordinates across all unpacking stages of a trace.
	maxStagePoints = 200000

	DefaultHierarchyMax = 20000
	MaxHierarchyMax     = 50000
)

// Options configure a Server.
type Options struct {
	MaxSnapMeters float64      // reject points farther than this from any node (default 2000)
	PoolSize      int          // routers per algorithm (default runtime.NumCPU())
	StallOnDemand bool         // CH query variant
	StaticDir     string       // serve the built frontend from here ("" = no static files)
	CORSOrigin    string       // value for Access-Control-Allow-Origin ("" = no CORS headers)
	Logger        *slog.Logger // request log (default slog.Default())
}

// Server holds the loaded data and implements the HTTP handlers.
type Server struct {
	g     *graph.Graph
	h     *ch.Hierarchy
	ix    *spatial.Index
	pools map[string]*algo.Pool
	opt   Options
	log   *slog.Logger
}

// New prepares a server: it builds the reverse graph, the A* speed bound,
// the spatial index and one router pool per algorithm.
func New(g *graph.Graph, h *ch.Hierarchy, opt Options) (*Server, error) {
	if err := h.Matches(g.NumNodes(), g.NumEdges()); err != nil {
		return nil, err
	}
	if opt.MaxSnapMeters <= 0 {
		opt.MaxSnapMeters = DefaultMaxSnap
	}
	if opt.PoolSize <= 0 {
		opt.PoolSize = runtime.NumCPU()
	}
	if opt.Logger == nil {
		opt.Logger = slog.Default()
	}
	rev := g.Reverse()
	heur := algo.NewHeuristic(g)
	stall := opt.StallOnDemand
	s := &Server{g: g, h: h, ix: spatial.New(g.Lat, g.Lon), opt: opt, log: opt.Logger}
	s.pools = map[string]*algo.Pool{
		"dijkstra": algo.NewPool(func() algo.Router { return algo.NewDijkstra(g) }, opt.PoolSize),
		"bidir":    algo.NewPool(func() algo.Router { return algo.NewBidirectional(g, rev) }, opt.PoolSize),
		"astar":    algo.NewPool(func() algo.Router { return algo.NewAStar(g, heur) }, opt.PoolSize),
		"ch":       algo.NewPool(func() algo.Router { return ch.NewRouter(h, stall) }, opt.PoolSize),
	}
	return s, nil
}

// Handler returns the complete HTTP handler including middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("GET /api/route", s.handleRoute)
	mux.HandleFunc("GET /api/compare", s.handleCompare)
	mux.HandleFunc("GET /api/hierarchy", s.handleHierarchy)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such endpoint")
	})
	if s.opt.StaticDir != "" {
		mux.Handle("/", spaHandler(s.opt.StaticDir))
	}
	var h http.Handler = mux
	h = gzipMiddleware(h)
	if s.opt.CORSOrigin != "" {
		h = corsMiddleware(s.opt.CORSOrigin, h)
	}
	h = recoverMiddleware(s.log, h)
	h = logMiddleware(s.log, h)
	return h
}

// ---- response types (mirrored in web/src/api.ts) ----

// InfoResponse is the body of GET /api/info.
type InfoResponse struct {
	Nodes      int        `json:"nodes"`
	Edges      int        `json:"edges"`
	Shortcuts  int        `json:"shortcuts"`
	BBox       [4]float64 `json:"bbox"` // minLat, minLon, maxLat, maxLon
	Algorithms []string   `json:"algorithms"`
}

// SnappedPoint describes where a requested coordinate was snapped to.
type SnappedPoint struct {
	Lat          float64 `json:"lat"`
	Lon          float64 `json:"lon"`
	Node         uint32  `json:"node"`
	OffsetMeters float64 `json:"offset_meters"`
}

// Snapped holds both endpoints.
type Snapped struct {
	From SnappedPoint `json:"from"`
	To   SnappedPoint `json:"to"`
}

// RouteStats are the work counters of one query.
type RouteStats struct {
	NodesSettled int   `json:"nodes_settled"`
	EdgesRelaxed int   `json:"edges_relaxed"`
	QueryMicros  int64 `json:"query_micros"`
}

// Debug carries the search frontier in settle order.
type Debug struct {
	Forward      [][2]float64 `json:"forward"`
	Backward     [][2]float64 `json:"backward"`
	TotalSettled int          `json:"total_settled"`
	Truncated    bool         `json:"truncated"`
	// CH explains a Contraction Hierarchies query (only for algo=ch).
	CH *CHTrace `json:"ch,omitempty"`
}

// TracePoint is one node settled by a CH search, as a vertex of a search tree.
type TracePoint struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
	// Parent indexes the same list (-1 for the search root).
	Parent   int  `json:"parent"`
	Shortcut bool `json:"shortcut"`
	// Rank is the node's importance in [0,1); 0.99 means top 1%.
	Rank float64 `json:"rank"`
	// DistSeconds is the travel time from the search root.
	DistSeconds float64 `json:"dist_seconds"`
	// SpanMeters is the straight-line distance to the parent: how far the edge
	// (or shortcut) used to reach this node jumps.
	SpanMeters  float64 `json:"span_meters"`
	UpEdges     int     `json:"up_edges"`
	UpShortcuts int     `json:"up_shortcuts"`
}

// MeetPoint is where the two CH searches met.
type MeetPoint struct {
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Rank float64 `json:"rank"`
}

// CHTrace is the step-by-step story of one Contraction Hierarchies query:
// the two upward search trees, the meeting node, and the unpacking of the
// route found in the hierarchy into real road segments.
type CHTrace struct {
	Forward  []TracePoint `json:"forward"`
	Backward []TracePoint `json:"backward"`
	Meet     MeetPoint    `json:"meet"`
	// Stages[0] is the route as the hierarchy sees it (nodes joined by
	// shortcuts); each later stage expands every remaining shortcut one level;
	// the last stage is the route over real roads. Intermediate stages are
	// dropped if the total size would be excessive.
	Stages [][][2]float64 `json:"stages"`
	// TotalNodes is the number of nodes the two searches settled together.
	TotalNodes int `json:"total_nodes"`
}

// HierarchyResponse is the body of GET /api/hierarchy.
type HierarchyResponse struct {
	// Nodes are [lat, lon, rank] triples, ordered by increasing rank, holding
	// the most important nodes (at most `max` of them).
	Nodes      [][3]float64 `json:"nodes"`
	TotalNodes int          `json:"total_nodes"`
	// MinRank is the lowest rank fraction included (0 when every node is).
	MinRank float64 `json:"min_rank"`
}

// RouteResponse is the body of GET /api/route and one entry of /api/compare.
type RouteResponse struct {
	Algo            string       `json:"algo"`
	Found           bool         `json:"found"`
	Snapped         Snapped      `json:"snapped"`
	DurationSeconds float64      `json:"duration_seconds"`
	DistanceMeters  float64      `json:"distance_meters"`
	Path            [][2]float64 `json:"path"`
	Stats           RouteStats   `json:"stats"`
	Debug           *Debug       `json:"debug,omitempty"`
}

// CompareResponse is the body of GET /api/compare.
type CompareResponse struct {
	Results []RouteResponse `json:"results"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// ---- handlers ----

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	minLat, minLon, maxLat, maxLon := s.ix.Bounds()
	writeJSON(w, http.StatusOK, InfoResponse{
		Nodes: s.g.NumNodes(), Edges: s.g.NumEdges(), Shortcuts: s.h.NumShortcuts(),
		BBox:       [4]float64{round6(minLat), round6(minLon), round6(maxLat), round6(maxLon)},
		Algorithms: Algorithms,
	})
}

// apiError is an error with an HTTP status.
type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return e.msg }

func badRequest(format string, a ...any) error {
	return &apiError{http.StatusBadRequest, fmt.Sprintf(format, a...)}
}

func unprocessable(format string, a ...any) error {
	return &apiError{http.StatusUnprocessableEntity, fmt.Sprintf(format, a...)}
}

// request is a parsed and validated query.
type request struct {
	src, dst   SnappedPoint
	debug      bool
	settledMax int
}

func (s *Server) parseRequest(r *http.Request) (request, error) {
	q := r.URL.Query()
	var req request
	from, err := parseLatLon(q.Get("from"))
	if err != nil {
		return req, badRequest("from: %v", err)
	}
	to, err := parseLatLon(q.Get("to"))
	if err != nil {
		return req, badRequest("to: %v", err)
	}
	switch q.Get("debug") {
	case "", "0", "false":
	case "1", "true":
		req.debug = true
	default:
		return req, badRequest("debug must be 0 or 1")
	}
	req.settledMax = DefaultSettledMax
	if v := q.Get("settled_max"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxSettledMax {
			return req, badRequest("settled_max must be an integer in [1, %d]", MaxSettledMax)
		}
		req.settledMax = n
	}
	if req.src, err = s.snap("from", from); err != nil {
		return req, err
	}
	if req.dst, err = s.snap("to", to); err != nil {
		return req, err
	}
	return req, nil
}

func (s *Server) snap(name string, p [2]float64) (SnappedPoint, error) {
	node, d := s.ix.Nearest(p[0], p[1])
	if d > s.opt.MaxSnapMeters {
		return SnappedPoint{}, unprocessable("%s point is %.0f m from the nearest road (limit %.0f m)", name, d, s.opt.MaxSnapMeters)
	}
	return SnappedPoint{Lat: round6(s.g.Lat[node]), Lon: round6(s.g.Lon[node]), Node: node, OffsetMeters: round1(d)}, nil
}

// parseLatLon parses "lat,lon" in degrees.
func parseLatLon(v string) ([2]float64, error) {
	if v == "" {
		return [2]float64{}, errors.New("missing; expected lat,lon")
	}
	a, b, ok := strings.Cut(v, ",")
	if !ok {
		return [2]float64{}, fmt.Errorf("%q: expected lat,lon", v)
	}
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if err1 != nil || err2 != nil || math.IsNaN(lat) || math.IsNaN(lon) {
		return [2]float64{}, fmt.Errorf("%q: not two numbers", v)
	}
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return [2]float64{}, fmt.Errorf("%q: latitude must be in [-90, 90] and longitude in [-180, 180]", v)
	}
	return [2]float64{lat, lon}, nil
}

func parseAlgo(name string) (string, error) {
	for _, a := range Algorithms {
		if name == a {
			return a, nil
		}
	}
	return "", badRequest("unknown algorithm %q (allowed: %s)", name, strings.Join(Algorithms, ", "))
}

func (s *Server) handleRoute(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("algo")
	if name == "" {
		name = "ch"
	}
	a, err := parseAlgo(name)
	if err != nil {
		writeErr(w, err)
		return
	}
	req, err := s.parseRequest(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	resp, err := s.route(a, req)
	if err != nil {
		writeErr(w, err)
		return
	}
	if !resp.Found {
		writeError(w, http.StatusUnprocessableEntity, "no route between the snapped points")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	names := Algorithms
	if v := r.URL.Query().Get("algos"); v != "" {
		names = nil
		for _, n := range strings.Split(v, ",") {
			a, err := parseAlgo(strings.TrimSpace(n))
			if err != nil {
				writeErr(w, err)
				return
			}
			names = append(names, a)
		}
	}
	req, err := s.parseRequest(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	out := CompareResponse{Results: make([]RouteResponse, 0, len(names))}
	for _, a := range names {
		resp, err := s.route(a, req)
		if err != nil {
			writeErr(w, err)
			return
		}
		if !resp.Found {
			writeError(w, http.StatusUnprocessableEntity, "no route between the snapped points")
			return
		}
		out.Results = append(out.Results, resp)
	}
	writeJSON(w, http.StatusOK, out)
}

// route runs one algorithm and builds its response object.
func (s *Server) route(name string, req request) (RouteResponse, error) {
	var (
		res   algo.Result
		trace *ch.Trace
		err   error
	)
	if name == "ch" && req.debug {
		// The trace reads the router's workspaces, so it has to be taken
		// before the router goes back to the pool.
		pool := s.pools[name]
		r := pool.Get()
		res, err = r.Query(req.src.Node, req.dst.Node, algo.Options{RecordSettled: true})
		if err == nil && res.Found && req.src.Node != req.dst.Node {
			if cr, ok := r.(*ch.Router); ok {
				if trace, err = cr.Trace(res); err != nil {
					s.log.Warn("ch trace failed", "err", err)
					trace, err = nil, nil
				}
			}
		}
		pool.Put(r)
	} else {
		res, err = s.pools[name].Query(req.src.Node, req.dst.Node, algo.Options{RecordSettled: req.debug})
	}
	if err != nil {
		return RouteResponse{}, err
	}
	resp := RouteResponse{
		Algo:    name,
		Found:   res.Found,
		Snapped: Snapped{From: req.src, To: req.dst},
		Stats: RouteStats{
			NodesSettled: res.Stats.NodesSettled,
			EdgesRelaxed: res.Stats.EdgesRelaxed,
			QueryMicros:  res.Stats.Duration.Microseconds(),
		},
		Path: [][2]float64{},
	}
	if res.Found {
		resp.DurationSeconds = float64(res.Distance) / 1000
		var meters float64
		for i, v := range res.Path {
			resp.Path = append(resp.Path, [2]float64{round6(s.g.Lat[v]), round6(s.g.Lon[v])})
			if i > 0 {
				u := res.Path[i-1]
				meters += geo.HaversineMeters(s.g.Lat[u], s.g.Lon[u], s.g.Lat[v], s.g.Lon[v])
			}
		}
		resp.DistanceMeters = round1(meters)
	}
	if req.debug {
		resp.Debug = s.debug(res, req.settledMax)
		if trace != nil {
			resp.Debug.CH = s.chTrace(trace)
		}
	}
	return resp, nil
}

// debug converts the settled lists into coordinates. If the total exceeds
// max, each list is subsampled evenly (keeping settle order) in proportion
// to its share, so the frontier keeps its shape; TotalSettled still reports
// the true count.
func (s *Server) debug(res algo.Result, max int) *Debug {
	total := len(res.Settled) + len(res.SettledBackward)
	d := &Debug{TotalSettled: total, Forward: [][2]float64{}, Backward: [][2]float64{}}
	keepF, keepB := len(res.Settled), len(res.SettledBackward)
	if total > max {
		d.Truncated = true
		keepF = int(int64(max) * int64(len(res.Settled)) / int64(total))
		keepB = max - keepF
	}
	d.Forward = s.sample(res.Settled, keepF)
	d.Backward = s.sample(res.SettledBackward, keepB)
	return d
}

// chTrace converts a ch.Trace into coordinates. It returns nil (and the
// caller falls back to the flat settled lists) if the trace is unusually
// large, which only happens on graphs that are not road networks.
func (s *Server) chTrace(t *ch.Trace) *CHTrace {
	if len(t.Forward)+len(t.Backward) > maxTraceNodes {
		return nil
	}
	point := func(list []ch.TraceNode, n ch.TraceNode) TracePoint {
		p := TracePoint{
			Lat: round6(s.g.Lat[n.Node]), Lon: round6(s.g.Lon[n.Node]),
			Parent: n.Parent, Shortcut: n.Shortcut, Rank: round4(n.Rank),
			DistSeconds: float64(n.DistMS) / 1000,
			UpEdges:     n.UpEdges, UpShortcuts: n.UpShortcuts,
		}
		if n.Parent >= 0 {
			q := list[n.Parent].Node
			p.SpanMeters = round1(geo.HaversineMeters(s.g.Lat[q], s.g.Lon[q], s.g.Lat[n.Node], s.g.Lon[n.Node]))
		}
		return p
	}
	out := &CHTrace{
		Forward:    make([]TracePoint, 0, len(t.Forward)),
		Backward:   make([]TracePoint, 0, len(t.Backward)),
		Meet:       MeetPoint{Lat: round6(s.g.Lat[t.Meet]), Lon: round6(s.g.Lon[t.Meet]), Rank: round4(t.MeetRank)},
		TotalNodes: len(t.Forward) + len(t.Backward),
	}
	for _, n := range t.Forward {
		out.Forward = append(out.Forward, point(t.Forward, n))
	}
	for _, n := range t.Backward {
		out.Backward = append(out.Backward, point(t.Backward, n))
	}
	total := 0
	for _, st := range t.Stages {
		total += len(st)
	}
	stages := t.Stages
	if total > maxStagePoints && len(stages) > 2 {
		stages = [][]uint32{stages[0], stages[len(stages)-1]}
	}
	for _, st := range stages {
		pts := make([][2]float64, len(st))
		for i, v := range st {
			pts[i] = [2]float64{round6(s.g.Lat[v]), round6(s.g.Lon[v])}
		}
		out.Stages = append(out.Stages, pts)
	}
	return out
}

// handleHierarchy serves the most important nodes of the hierarchy so the UI
// can show where the "highways" of the contraction order are.
func (s *Server) handleHierarchy(w http.ResponseWriter, r *http.Request) {
	max := DefaultHierarchyMax
	if v := r.URL.Query().Get("max"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxHierarchyMax {
			writeErr(w, badRequest("max must be an integer between 1 and %d", MaxHierarchyMax))
			return
		}
		max = n
	}
	n := s.g.NumNodes()
	cutoff := uint32(0)
	if n > max {
		cutoff = uint32(n - max)
	}
	ids := make([]uint32, 0, min(n, max))
	for v := 0; v < n; v++ {
		if s.h.Rank[v] >= cutoff {
			ids = append(ids, uint32(v))
		}
	}
	sort.Slice(ids, func(i, j int) bool { return s.h.Rank[ids[i]] < s.h.Rank[ids[j]] })
	resp := HierarchyResponse{
		Nodes:      make([][3]float64, 0, len(ids)),
		TotalNodes: n,
		MinRank:    round4(float64(cutoff) / float64(n)),
	}
	for _, v := range ids {
		resp.Nodes = append(resp.Nodes, [3]float64{
			round6(s.g.Lat[v]), round6(s.g.Lon[v]), round4(float64(s.h.Rank[v]) / float64(n)),
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// sample picks k evenly spaced elements of nodes (all if k >= len).
func (s *Server) sample(nodes []uint32, k int) [][2]float64 {
	k = min(k, len(nodes))
	out := make([][2]float64, 0, k)
	for i := 0; i < k; i++ {
		v := nodes[int(int64(i)*int64(len(nodes))/int64(k))]
		out = append(out, [2]float64{round6(s.g.Lat[v]), round6(s.g.Lon[v])})
	}
	return out
}

func round6(x float64) float64 { return math.Round(x*1e6) / 1e6 }
func round1(x float64) float64 { return math.Round(x*10) / 10 }
func round4(x float64) float64 { return math.Round(x*1e4) / 1e4 }

// ---- JSON helpers ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorResponse{Error: msg})
}

func writeErr(w http.ResponseWriter, err error) {
	var ae *apiError
	switch {
	case errors.As(err, &ae):
		writeError(w, ae.status, ae.msg)
	case errors.Is(err, algo.ErrNodeOutOfRange):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
