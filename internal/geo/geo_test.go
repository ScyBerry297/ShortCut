package geo

import (
	"math"
	"math/rand"
	"testing"
)

func TestHaversineKnownValues(t *testing.T) {
	quarter := math.Pi * EarthRadiusMeters / 2 // 90 degrees of arc
	oneDeg := math.Pi * EarthRadiusMeters / 180
	cases := []struct {
		name                   string
		lat1, lon1, lat2, lon2 float64
		want                   float64
	}{
		{"same point", 15.5, 73.8, 15.5, 73.8, 0},
		{"one degree latitude", 0, 0, 1, 0, oneDeg},
		{"one degree longitude on equator", 0, 0, 0, 1, oneDeg},
		{"equator to pole", 0, 0, 90, 0, quarter},
		{"quarter of equator", 0, 0, 0, 90, quarter},
		{"antipodal", 0, 0, 0, 180, 2 * quarter},
		{"antipodal through pole", 45, 10, -45, -170, 2 * quarter},
		{"across antimeridian", 0, 179.5, 0, -179.5, oneDeg},
	}
	for _, c := range cases {
		got := HaversineMeters(c.lat1, c.lon1, c.lat2, c.lon2)
		if math.Abs(got-c.want) > 1e-6*math.Max(1, c.want) {
			t.Errorf("%s: got %.6f m, want %.6f m", c.name, got, c.want)
		}
	}
}

func TestHaversineLongitudeShrinksWithLatitude(t *testing.T) {
	// One degree of longitude at 60N is about half of one at the equator.
	eq := HaversineMeters(0, 0, 0, 1)
	at60 := HaversineMeters(60, 0, 60, 1)
	if r := at60 / eq; math.Abs(r-0.5) > 1e-4 {
		t.Errorf("ratio at 60N = %.6f, want about 0.5", r)
	}
}

func TestHaversineProperties(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	pt := func() (float64, float64) { return rng.Float64()*180 - 90, rng.Float64()*360 - 180 }
	for i := 0; i < 10000; i++ {
		a1, o1 := pt()
		a2, o2 := pt()
		a3, o3 := pt()
		d12 := HaversineMeters(a1, o1, a2, o2)
		d21 := HaversineMeters(a2, o2, a1, o1)
		if math.IsNaN(d12) || d12 < 0 || d12 > math.Pi*EarthRadiusMeters+1e-6 {
			t.Fatalf("distance %v out of [0, pi*R] for (%v,%v)-(%v,%v)", d12, a1, o1, a2, o2)
		}
		if math.Abs(d12-d21) > 1e-6 {
			t.Fatalf("not symmetric: %v vs %v", d12, d21)
		}
		d13 := HaversineMeters(a1, o1, a3, o3)
		d23 := HaversineMeters(a2, o2, a3, o3)
		if d13 > d12+d23+1e-6 {
			t.Fatalf("triangle inequality violated: %v > %v + %v", d13, d12, d23)
		}
	}
}

func TestHaversineShortDistance(t *testing.T) {
	// About 1.1 m north; haversine must stay accurate at road-edge scale.
	got := HaversineMeters(15.0, 73.0, 15.00001, 73.0)
	want := 0.00001 * math.Pi / 180 * EarthRadiusMeters
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("short distance: got %.12f m, want %.12f m", got, want)
	}
}
