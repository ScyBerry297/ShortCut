package spatial

import (
	"math"
	"math/rand"
	"testing"

	"github.com/ScyBerry297/routing-engine/internal/testgraphs"
)

func check(t *testing.T, ix *Index, lat, lon []float64, qLat, qLon float64) {
	t.Helper()
	gotN, gotD := ix.Nearest(qLat, qLon)
	wantN, wantD := BruteForce(lat, lon, qLat, qLon)
	if gotN != wantN || gotD != wantD {
		t.Fatalf("Nearest(%v, %v) = node %d at %.6f m, want node %d at %.6f m (brute force)", qLat, qLon, gotN, gotD, wantN, wantD)
	}
}

func TestMatchesBruteForceRealData(t *testing.T) {
	g, err := testgraphs.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	ix := New(g.Lat, g.Lon)
	minLat, minLon, maxLat, maxLon := ix.Bounds()
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 5000; i++ {
		// Inside the box, in a margin around it, and far away.
		var qLat, qLon float64
		switch i % 3 {
		case 0:
			qLat = minLat + rng.Float64()*(maxLat-minLat)
			qLon = minLon + rng.Float64()*(maxLon-minLon)
		case 1:
			qLat = minLat - 0.2 + rng.Float64()*(maxLat-minLat+0.4)
			qLon = minLon - 0.2 + rng.Float64()*(maxLon-minLon+0.4)
		case 2:
			qLat = -60 + rng.Float64()*120
			qLon = -170 + rng.Float64()*340
		}
		check(t, ix, g.Lat, g.Lon, qLat, qLon)
	}
	// Exactly on nodes: distance 0 and (for unique coordinates) that node.
	for i := 0; i < 1000; i++ {
		v := rng.Intn(g.NumNodes())
		n, d := ix.Nearest(g.Lat[v], g.Lon[v])
		if d != 0 || g.Lat[n] != g.Lat[v] || g.Lon[n] != g.Lon[v] {
			t.Fatalf("query on node %d returned node %d at %v m", v, n, d)
		}
		check(t, ix, g.Lat, g.Lon, g.Lat[v], g.Lon[v])
	}
}

func TestMatchesBruteForceClusteredData(t *testing.T) {
	// Very uneven density: a dense cluster plus sparse outliers, so many
	// cells are empty and the ring stopping rule matters.
	rng := rand.New(rand.NewSource(3))
	var lat, lon []float64
	for i := 0; i < 3000; i++ {
		lat = append(lat, 48+rng.NormFloat64()*0.002)
		lon = append(lon, 11+rng.NormFloat64()*0.002)
	}
	for i := 0; i < 30; i++ {
		lat = append(lat, 47.5+rng.Float64())
		lon = append(lon, 10.5+rng.Float64())
	}
	ix := New(lat, lon)
	for i := 0; i < 3000; i++ {
		check(t, ix, lat, lon, 47.4+rng.Float64()*1.2, 10.4+rng.Float64()*1.2)
	}
}

func TestHighLatitude(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	var lat, lon []float64
	for i := 0; i < 2000; i++ {
		lat = append(lat, 69+rng.Float64()*2)
		lon = append(lon, 18+rng.Float64()*6)
	}
	ix := New(lat, lon)
	for i := 0; i < 2000; i++ {
		check(t, ix, lat, lon, 68.5+rng.Float64()*3, 17+rng.Float64()*8)
	}
}

func TestDegenerateInputs(t *testing.T) {
	empty := New(nil, nil)
	if _, d := empty.Nearest(1, 2); !math.IsInf(d, 1) {
		t.Errorf("empty index: distance %v, want +Inf", d)
	}
	one := New([]float64{10}, []float64{20})
	if n, d := one.Nearest(10.001, 20); n != 0 || d < 100 || d > 120 {
		t.Errorf("single node: got %d at %v m", n, d)
	}
	// All nodes on one line (zero-height bounding box) and duplicates.
	lat := []float64{5, 5, 5, 5, 5}
	lon := []float64{1, 1.001, 1.002, 1.002, 1.01}
	ix := New(lat, lon)
	for _, q := range [][2]float64{{5, 1.0021}, {5.1, 1.005}, {4, 0}, {5, 1.002}} {
		check(t, ix, lat, lon, q[0], q[1])
	}
}

func BenchmarkGridNearest(b *testing.B) {
	g, err := testgraphs.Fixture()
	if err != nil {
		b.Fatal(err)
	}
	ix := New(g.Lat, g.Lon)
	minLat, minLon, maxLat, maxLon := ix.Bounds()
	rng := rand.New(rand.NewSource(1))
	qs := make([][2]float64, 1024)
	for i := range qs {
		qs[i] = [2]float64{minLat + rng.Float64()*(maxLat-minLat), minLon + rng.Float64()*(maxLon-minLon)}
	}
	i := 0
	for b.Loop() {
		q := qs[i%len(qs)]
		i++
		ix.Nearest(q[0], q[1])
	}
}

func BenchmarkBruteForceNearest(b *testing.B) {
	g, err := testgraphs.Fixture()
	if err != nil {
		b.Fatal(err)
	}
	minLat, maxLat := 42.43, 42.65
	minLon, maxLon := 1.41, 1.78
	rng := rand.New(rand.NewSource(1))
	i := 0
	for b.Loop() {
		i++
		BruteForce(g.Lat, g.Lon, minLat+rng.Float64()*(maxLat-minLat), minLon+rng.Float64()*(maxLon-minLon))
	}
}
