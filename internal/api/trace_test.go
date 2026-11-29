package api

import (
	"fmt"
	"testing"

	"github.com/ScyBerry297/routing-engine/internal/testgraphs"
)

func TestCHDebugCarriesTrace(t *testing.T) {
	s, g := server(t)
	for _, p := range testgraphs.Pairs(g.NumNodes(), 25, 4) {
		if p[0] == p[1] {
			continue
		}
		var r RouteResponse
		url := fmt.Sprintf("/api/route?from=%s&to=%s&algo=ch&debug=1", pt(g, int(p[0])), pt(g, int(p[1])))
		if code := get(t, s.Handler(), url, &r); code != 200 {
			t.Fatalf("status %d for %s", code, url)
		}
		if r.Debug == nil || r.Debug.CH == nil {
			t.Fatalf("%d->%d: CH debug output has no trace", p[0], p[1])
		}
		tr := r.Debug.CH
		if len(tr.Forward) != len(r.Debug.Forward) || len(tr.Backward) != len(r.Debug.Backward) {
			t.Errorf("trace lists %d/%d nodes but flat debug lists %d/%d",
				len(tr.Forward), len(tr.Backward), len(r.Debug.Forward), len(r.Debug.Backward))
		}
		if tr.TotalNodes != r.Stats.NodesSettled {
			t.Errorf("trace total %d != nodes_settled %d", tr.TotalNodes, r.Stats.NodesSettled)
		}
		if len(tr.Stages) == 0 {
			t.Fatal("trace has no stages")
		}
		last := tr.Stages[len(tr.Stages)-1]
		if fmt.Sprint(last) != fmt.Sprint(r.Path) {
			t.Errorf("last stage (%d points) differs from the route (%d points)", len(last), len(r.Path))
		}
		if tr.Meet.Rank <= 0 || tr.Meet.Rank >= 1 {
			t.Errorf("meeting rank %v out of range", tr.Meet.Rank)
		}
		for _, list := range [][]TracePoint{tr.Forward, tr.Backward} {
			for i, n := range list {
				if n.Parent >= i {
					t.Fatalf("node %d lists parent %d", i, n.Parent)
				}
				if n.Parent >= 0 && n.SpanMeters <= 0 {
					t.Errorf("node %d has a parent but span %v", i, n.SpanMeters)
				}
			}
		}
	}
}

func TestTraceOnlyForCHWithDebug(t *testing.T) {
	s, g := server(t)
	from, to := pt(g, 10), pt(g, 9000)
	var r RouteResponse
	get(t, s.Handler(), fmt.Sprintf("/api/route?from=%s&to=%s&algo=ch", from, to), &r)
	if r.Debug != nil {
		t.Error("debug present without debug=1")
	}
	for _, a := range []string{"dijkstra", "bidir", "astar"} {
		var r RouteResponse
		get(t, s.Handler(), fmt.Sprintf("/api/route?from=%s&to=%s&algo=%s&debug=1", from, to, a), &r)
		if r.Debug == nil || r.Debug.CH != nil {
			t.Errorf("%s: debug.ch should be absent (debug=%v)", a, r.Debug)
		}
	}
}

func TestCHTraceSameNode(t *testing.T) {
	s, g := server(t)
	var r RouteResponse
	url := fmt.Sprintf("/api/route?from=%s&to=%s&algo=ch&debug=1", pt(g, 7), pt(g, 7))
	if code := get(t, s.Handler(), url, &r); code != 200 {
		t.Fatalf("status %d", code)
	}
	if r.Debug == nil || r.Debug.CH != nil {
		t.Errorf("same-node query should have debug but no trace: %+v", r.Debug)
	}
}

func TestHierarchyEndpoint(t *testing.T) {
	s, g := server(t)
	var all HierarchyResponse
	if code := get(t, s.Handler(), "/api/hierarchy?max=50000", &all); code != 200 {
		t.Fatalf("status %d", code)
	}
	if all.TotalNodes != g.NumNodes() {
		t.Errorf("total_nodes = %d, want %d", all.TotalNodes, g.NumNodes())
	}
	if g.NumNodes() <= MaxHierarchyMax && (len(all.Nodes) != g.NumNodes() || all.MinRank != 0) {
		t.Errorf("small graph should be returned whole: got %d of %d nodes, min_rank %v", len(all.Nodes), g.NumNodes(), all.MinRank)
	}
	for i := 1; i < len(all.Nodes); i++ {
		if all.Nodes[i][2] < all.Nodes[i-1][2] {
			t.Fatalf("nodes not ordered by rank at %d", i)
		}
	}

	var top HierarchyResponse
	if code := get(t, s.Handler(), "/api/hierarchy?max=100", &top); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(top.Nodes) != 100 {
		t.Fatalf("max=100 returned %d nodes", len(top.Nodes))
	}
	if top.MinRank <= 0.9 || top.Nodes[0][2] < top.MinRank {
		t.Errorf("top 100 of %d nodes should be the top ranks: min_rank %v, first %v", g.NumNodes(), top.MinRank, top.Nodes[0])
	}
	for _, bad := range []string{"0", "-1", "x", "99999999"} {
		if code := get(t, s.Handler(), "/api/hierarchy?max="+bad, nil); code != 400 {
			t.Errorf("max=%s: status %d, want 400", bad, code)
		}
	}
}
