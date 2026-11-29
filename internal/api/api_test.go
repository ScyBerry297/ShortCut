package api

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ScyBerry297/routing-engine/internal/ch"
	"github.com/ScyBerry297/routing-engine/internal/graph"
	"github.com/ScyBerry297/routing-engine/internal/testgraphs"
)

var (
	setupOnce sync.Once
	testSrv   *Server
	testG     *graph.Graph
	setupErr  error
)

func server(t *testing.T) (*Server, *graph.Graph) {
	t.Helper()
	setupOnce.Do(func() {
		testG, setupErr = testgraphs.Fixture()
		if setupErr != nil {
			return
		}
		var h *ch.Hierarchy
		h, _, setupErr = ch.Build(testG, ch.DefaultParams())
		if setupErr != nil {
			return
		}
		testSrv, setupErr = New(testG, h, Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	})
	if setupErr != nil {
		t.Fatal(setupErr)
	}
	return testSrv, testG
}

// get performs a request and decodes the JSON body into out (if non-nil).
func get(t *testing.T, h http.Handler, url string, out any) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("GET %s: status %d, body %q is not JSON: %v", url, rec.Code, rec.Body.String(), err)
		}
	}
	return rec.Code
}

func pt(g *graph.Graph, v int) string { return fmt.Sprintf("%.6f,%.6f", g.Lat[v], g.Lon[v]) }

func TestHealthz(t *testing.T) {
	s, _ := server(t)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != 200 || rec.Body.String() != "ok" {
		t.Errorf("healthz: %d %q, want 200 \"ok\"", rec.Code, rec.Body.String())
	}
}

func TestInfo(t *testing.T) {
	s, g := server(t)
	var info InfoResponse
	if code := get(t, s.Handler(), "/api/info", &info); code != 200 {
		t.Fatalf("status %d", code)
	}
	if info.Nodes != g.NumNodes() || info.Edges != g.NumEdges() || info.Shortcuts <= 0 {
		t.Errorf("info = %+v", info)
	}
	if info.BBox[0] >= info.BBox[2] || info.BBox[1] >= info.BBox[3] {
		t.Errorf("bbox not ordered min..max: %v", info.BBox)
	}
	if strings.Join(info.Algorithms, ",") != "dijkstra,bidir,astar,ch" {
		t.Errorf("algorithms = %v", info.Algorithms)
	}
}

func TestRouteEachAlgorithm(t *testing.T) {
	s, g := server(t)
	from, to := pt(g, 10), pt(g, 9000)
	var dist []float64
	for _, a := range Algorithms {
		var r RouteResponse
		url := fmt.Sprintf("/api/route?from=%s&to=%s&algo=%s", from, to, a)
		if code := get(t, s.Handler(), url, &r); code != 200 {
			t.Fatalf("%s: status %d", a, code)
		}
		if r.Algo != a || !r.Found || len(r.Path) < 2 || r.DurationSeconds <= 0 || r.DistanceMeters <= 0 {
			t.Fatalf("%s: unexpected response %+v", a, r)
		}
		if r.Snapped.From.Node != 10 || r.Snapped.To.Node != 9000 || r.Snapped.From.OffsetMeters > 0.2 {
			t.Errorf("%s: snapped = %+v, want nodes 10 and 9000 with ~0 offset", a, r.Snapped)
		}
		if r.Path[0] != [2]float64{round6(g.Lat[10]), round6(g.Lon[10])} {
			t.Errorf("%s: path starts at %v, want node 10", a, r.Path[0])
		}
		if r.Debug != nil {
			t.Errorf("%s: debug present without debug=1", a)
		}
		if r.Stats.NodesSettled <= 0 {
			t.Errorf("%s: stats %+v", a, r.Stats)
		}
		dist = append(dist, r.DurationSeconds)
	}
	for i := range dist {
		if dist[i] != dist[0] {
			t.Errorf("%s duration %v differs from dijkstra %v", Algorithms[i], dist[i], dist[0])
		}
	}
	// Default algorithm is ch.
	var r RouteResponse
	get(t, s.Handler(), fmt.Sprintf("/api/route?from=%s&to=%s", from, to), &r)
	if r.Algo != "ch" {
		t.Errorf("default algo = %q, want ch", r.Algo)
	}
}

func TestCompareAgreesOnManyQueries(t *testing.T) {
	s, g := server(t)
	for _, p := range testgraphs.Pairs(g.NumNodes(), 40, 3) {
		var c CompareResponse
		url := fmt.Sprintf("/api/compare?from=%s&to=%s", pt(g, int(p[0])), pt(g, int(p[1])))
		if code := get(t, s.Handler(), url, &c); code != 200 {
			t.Fatalf("status %d for %s", code, url)
		}
		if len(c.Results) != 4 {
			t.Fatalf("got %d results, want 4", len(c.Results))
		}
		for i, r := range c.Results {
			if r.Algo != Algorithms[i] {
				t.Errorf("result %d is %s, want %s (request order)", i, r.Algo, Algorithms[i])
			}
			if r.DurationSeconds != c.Results[0].DurationSeconds {
				t.Fatalf("%s duration %v != dijkstra %v", r.Algo, r.DurationSeconds, c.Results[0].DurationSeconds)
			}
		}
	}
	var c CompareResponse
	get(t, s.Handler(), fmt.Sprintf("/api/compare?from=%s&to=%s&algos=ch,dijkstra", pt(g, 1), pt(g, 2)), &c)
	if len(c.Results) != 2 || c.Results[0].Algo != "ch" || c.Results[1].Algo != "dijkstra" {
		t.Errorf("algos=ch,dijkstra returned %d results in the wrong order", len(c.Results))
	}
}

func TestDebugAndTruncation(t *testing.T) {
	s, g := server(t)
	from, to := pt(g, 5), pt(g, 15000)
	var full CompareResponse
	get(t, s.Handler(), fmt.Sprintf("/api/compare?from=%s&to=%s&debug=1&settled_max=500000", from, to), &full)
	for _, r := range full.Results {
		d := r.Debug
		if d == nil {
			t.Fatalf("%s: no debug", r.Algo)
		}
		if d.Truncated || len(d.Forward)+len(d.Backward) != d.TotalSettled || d.TotalSettled != r.Stats.NodesSettled {
			t.Errorf("%s: debug fw=%d bw=%d total=%d truncated=%v, settled=%d", r.Algo, len(d.Forward), len(d.Backward), d.TotalSettled, d.Truncated, r.Stats.NodesSettled)
		}
		bidirectional := r.Algo == "bidir" || r.Algo == "ch"
		if bidirectional != (len(d.Backward) > 0) {
			t.Errorf("%s: backward frontier has %d points", r.Algo, len(d.Backward))
		}
	}
	dijkstraFull := full.Results[0].Debug

	var tr RouteResponse
	get(t, s.Handler(), fmt.Sprintf("/api/route?from=%s&to=%s&algo=dijkstra&debug=1&settled_max=100", from, to), &tr)
	d := tr.Debug
	if !d.Truncated || len(d.Forward)+len(d.Backward) != 100 || d.TotalSettled != dijkstraFull.TotalSettled {
		t.Fatalf("truncated debug: %d points, total %d, truncated %v; want 100 points, total %d",
			len(d.Forward)+len(d.Backward), d.TotalSettled, d.Truncated, dijkstraFull.TotalSettled)
	}
	// Subsampling keeps settle order: the sample is a subsequence of the full list.
	j := 0
	for _, p := range d.Forward {
		for j < len(dijkstraFull.Forward) && dijkstraFull.Forward[j] != p {
			j++
		}
		if j == len(dijkstraFull.Forward) {
			t.Fatal("truncated frontier is not an in-order subsequence of the full frontier")
		}
		j++
	}
	if d.Forward[0] != dijkstraFull.Forward[0] {
		t.Error("truncated frontier should start with the source")
	}
}

func TestErrors(t *testing.T) {
	s, g := server(t)
	ok := pt(g, 0)
	cases := []struct {
		url    string
		status int
	}{
		{"/api/route?to=" + ok, 400},
		{"/api/route?from=" + ok, 400},
		{"/api/route?from=abc&to=" + ok, 400},
		{"/api/route?from=1&to=" + ok, 400},
		{"/api/route?from=91,0&to=" + ok, 400},
		{"/api/route?from=0,181&to=" + ok, 400},
		{"/api/route?from=NaN,1&to=" + ok, 400},
		{"/api/route?from=" + ok + "&to=" + ok + "&algo=bogus", 400},
		{"/api/route?from=" + ok + "&to=" + ok + "&debug=2", 400},
		{"/api/route?from=" + ok + "&to=" + ok + "&settled_max=0", 400},
		{"/api/route?from=" + ok + "&to=" + ok + "&settled_max=x", 400},
		{"/api/route?from=" + ok + "&to=" + ok + "&settled_max=99999999", 400},
		{"/api/compare?from=" + ok + "&to=" + ok + "&algos=ch,nope", 400},
		{"/api/route?from=48.85,2.35&to=" + ok, 422}, // Paris: far from Andorra
		{"/api/compare?from=" + ok + "&to=0,0", 422},
		{"/api/nothing", 404},
	}
	for _, c := range cases {
		var e errorResponse
		code := get(t, s.Handler(), c.url, &e)
		if code != c.status || e.Error == "" {
			t.Errorf("GET %s: status %d error %q, want status %d with a message", c.url, code, e.Error, c.status)
		}
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/route", nil))
	if rec.Code != http.StatusMethodNotAllowed && rec.Code != http.StatusNotFound {
		t.Errorf("POST /api/route: status %d, want 405 or 404", rec.Code)
	}
}

func TestSameSourceAndTarget(t *testing.T) {
	s, g := server(t)
	var r RouteResponse
	if code := get(t, s.Handler(), fmt.Sprintf("/api/route?from=%s&to=%s", pt(g, 7), pt(g, 7)), &r); code != 200 {
		t.Fatalf("status %d", code)
	}
	if !r.Found || r.DurationSeconds != 0 || r.DistanceMeters != 0 || len(r.Path) != 1 {
		t.Errorf("src==dst: %+v", r)
	}
}

func TestGzip(t *testing.T) {
	s, g := server(t)
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/route?from=%s&to=%s&algo=dijkstra&debug=1", pt(g, 1), pt(g, 12000)), nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("no gzip encoding; headers %v", rec.Header())
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	var r RouteResponse
	if err := json.NewDecoder(zr).Decode(&r); err != nil || !r.Found {
		t.Fatalf("decoding gzipped body: %v", err)
	}
}

func TestConcurrentRequests(t *testing.T) {
	s, g := server(t)
	h := s.Handler()
	pairs := testgraphs.Pairs(g.NumNodes(), 64, 9)
	var wg sync.WaitGroup
	errs := make(chan string, len(pairs))
	for _, p := range pairs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var c CompareResponse
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/compare?from=%s&to=%s&debug=1", pt(g, int(p[0])), pt(g, int(p[1]))), nil))
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &c) != nil {
				errs <- fmt.Sprintf("status %d", rec.Code)
				return
			}
			for _, r := range c.Results {
				if r.DurationSeconds != c.Results[0].DurationSeconds {
					errs <- "algorithms disagree under concurrency"
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

func TestStaticAndCORS(t *testing.T) {
	_, g := server(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, _, err := ch.Build(g, ch.DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(g, h, Options{StaticDir: dir, CORSOrigin: "http://localhost:5173", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"/": "app", "/app.js": "console", "/some/client/route": "app"} {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("GET %s: %d %q", path, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/info", nil))
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Error("missing CORS header")
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, "/api/info", nil))
	if rec.Code != http.StatusNoContent {
		t.Errorf("preflight status %d, want 204", rec.Code)
	}
}

func TestMismatchedFilesRejected(t *testing.T) {
	_, g := server(t)
	other := testgraphs.Grid(5, 5, 3, 1)
	h, _, _ := ch.Build(other, ch.DefaultParams())
	if _, err := New(g, h, Options{}); err == nil {
		t.Error("New accepted a CH built for a different graph")
	}
}

func TestPanicRecovery(t *testing.T) {
	h := recoverMiddleware(slog.New(slog.NewTextHandler(io.Discard, nil)), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/x", nil))
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "internal error") {
		t.Errorf("panic: status %d body %q", rec.Code, rec.Body.String())
	}
}

func TestSubsample(t *testing.T) {
	s, _ := server(t)
	nodes := []uint32{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	if got := s.sample(nodes, 5); len(got) != 5 {
		t.Errorf("sample 5 of 10 returned %d", len(got))
	}
	if got := s.sample(nodes, 50); len(got) != 10 {
		t.Errorf("sample 50 of 10 returned %d", len(got))
	}
	if got := s.sample(nil, 5); len(got) != 0 {
		t.Errorf("sample of empty returned %d", len(got))
	}
}
