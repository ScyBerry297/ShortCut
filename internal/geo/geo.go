// Package geo holds the small amount of spherical geometry the engine needs.
//
// Every distance in the project (edge lengths during OSM parsing, the A*
// heuristic, snapping, API output) goes through HaversineMeters so that all
// components agree on one Earth model. In particular the A* heuristic is only
// admissible because it uses the same distance function that produced the
// edge weights.
package geo

import "math"

// EarthRadiusMeters is the mean Earth radius (IUGG value), in meters.
const EarthRadiusMeters = 6371008.8

const degToRad = math.Pi / 180

// HaversineMeters returns the great-circle distance in meters between two
// points given in degrees, on a sphere of radius EarthRadiusMeters.
//
// The haversine form is numerically stable for short distances, which is
// what road edges are (often a few meters). The argument to Asin is clamped
// to 1 so rounding cannot produce NaN for near-antipodal points.
func HaversineMeters(lat1, lon1, lat2, lon2 float64) float64 {
	phi1 := lat1 * degToRad
	phi2 := lat2 * degToRad
	dPhi := (lat2 - lat1) * degToRad
	dLambda := (lon2 - lon1) * degToRad
	s1 := math.Sin(dPhi / 2)
	s2 := math.Sin(dLambda / 2)
	a := s1*s1 + math.Cos(phi1)*math.Cos(phi2)*s2*s2
	return 2 * EarthRadiusMeters * math.Asin(math.Min(1, math.Sqrt(a)))
}
