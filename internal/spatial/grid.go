// Package spatial snaps a map coordinate to the nearest graph node.
//
// It uses a uniform grid over the bounding box of the nodes. A grid was
// chosen over a k-d tree because road nodes are spread fairly evenly at the
// scale of a few hundred meters, a grid needs only two flat arrays (CSR of
// node IDs per cell), and its query is easy to prove correct: cells are
// visited in square rings around the query cell, and the search stops once
// no unvisited cell can contain anything closer than the best node found.
package spatial

import (
	"math"
	"slices"

	"github.com/ScyBerry297/routing-engine/internal/geo"
)

// TargetPerCell is the average number of nodes per cell the grid aims for.
// Smaller cells mean fewer distance computations per ring but more rings;
// around 16 keeps both small.
const TargetPerCell = 16

// Index is an immutable nearest-node index. It is safe for concurrent use.
type Index struct {
	lat, lon         []float64
	minLat, minLon   float64
	maxLat, maxLon   float64
	cellLat, cellLon float64 // cell size in degrees
	cols, rows       int
	cellStart        []uint32 // CSR: nodes of cell c are cellNodes[cellStart[c]:cellStart[c+1]]
	cellNodes        []uint32
}

// New builds an index over nodes with the given coordinates (degrees).
// The slices are retained, not copied.
func New(lat, lon []float64) *Index {
	ix := &Index{lat: lat, lon: lon}
	n := len(lat)
	if n == 0 {
		return ix
	}
	ix.minLat, ix.maxLat = slices.Min(lat), slices.Max(lat)
	ix.minLon, ix.maxLon = slices.Min(lon), slices.Max(lon)

	// Choose square-ish cells in meters: a degree of longitude is
	// cos(lat) times shorter than a degree of latitude.
	midCos := math.Max(math.Cos((ix.minLat+ix.maxLat)/2*math.Pi/180), 0.01)
	h := math.Max(ix.maxLat-ix.minLat, 1e-6)
	w := math.Max((ix.maxLon-ix.minLon)*midCos, 1e-6)
	cells := math.Max(1, float64(n)/TargetPerCell)
	side := math.Sqrt(h * w / cells) // in "latitude degrees"
	ix.rows = max(1, int(math.Ceil(h/side)))
	ix.cols = max(1, int(math.Ceil(w/side)))
	ix.cellLat = math.Max(ix.maxLat-ix.minLat, 1e-9) / float64(ix.rows)
	ix.cellLon = math.Max(ix.maxLon-ix.minLon, 1e-9) / float64(ix.cols)

	// Counting sort of nodes into cells.
	ix.cellStart = make([]uint32, ix.rows*ix.cols+1)
	cellOf := make([]uint32, n)
	for v := 0; v < n; v++ {
		r, c := ix.cell(lat[v], lon[v])
		r, c = clamp(r, 0, ix.rows-1), clamp(c, 0, ix.cols-1)
		cellOf[v] = uint32(r*ix.cols + c)
		ix.cellStart[cellOf[v]+1]++
	}
	for i := 1; i < len(ix.cellStart); i++ {
		ix.cellStart[i] += ix.cellStart[i-1]
	}
	pos := slices.Clone(ix.cellStart[:len(ix.cellStart)-1])
	ix.cellNodes = make([]uint32, n)
	for v := 0; v < n; v++ {
		ix.cellNodes[pos[cellOf[v]]] = uint32(v)
		pos[cellOf[v]]++
	}
	return ix
}

// Size returns the number of indexed nodes.
func (ix *Index) Size() int { return len(ix.lat) }

// Bounds returns the bounding box of the indexed nodes.
func (ix *Index) Bounds() (minLat, minLon, maxLat, maxLon float64) {
	return ix.minLat, ix.minLon, ix.maxLat, ix.maxLon
}

// cell returns the (unclamped) row and column containing a point.
func (ix *Index) cell(lat, lon float64) (row, col int) {
	return int(math.Floor((lat - ix.minLat) / ix.cellLat)), int(math.Floor((lon - ix.minLon) / ix.cellLon))
}

func clamp(x, lo, hi int) int { return min(max(x, lo), hi) }

// Nearest returns the node closest to (lat, lon) by great-circle distance,
// and that distance in meters. Ties are broken by the smaller node ID.
// It returns (0, +Inf) if the index is empty.
//
// Rings: ring r is the set of cells at Chebyshev distance exactly r from the
// query cell. After rings 0..r are scanned, every unvisited cell lies
// outside the box of rows [qr-r, qr+r] and columns [qc-r, qc+r], so any
// unvisited node is at least as far as the nearest side of that box:
//
//   - a parallel (circle of constant latitude) at angular offset dPhi is
//     exactly R*dPhi away along the meridian;
//   - a meridian at longitude offset dLambda (< 90 degrees) is
//     R*asin(cos(lat)*sin(dLambda)) away (spherical right triangle); at
//     90 degrees or more its closest point is the nearer pole.
//
// Longitudes are not wrapped, so a region that straddles the antimeridian
// (+-180 degrees) is not supported.
//
// The search stops once the best distance is <= that lower bound, so the
// answer is exact, not approximate.
func (ix *Index) Nearest(lat, lon float64) (node uint32, distMeters float64) {
	if len(ix.lat) == 0 {
		return 0, math.Inf(1)
	}
	qr, qc := ix.cell(lat, lon)
	best, bestD := uint32(0), math.Inf(1)

	// A point far outside the grid would otherwise walk many empty rings:
	// start at the first ring that touches the grid.
	r0 := max(0, -qr, qr-(ix.rows-1), -qc, qc-(ix.cols-1))
	rMax := max(qr, ix.rows-1-qr, qc, ix.cols-1-qc) // ring that covers the whole grid
	for r := r0; r <= rMax; r++ {
		ix.scanRing(qr, qc, r, lat, lon, &best, &bestD)
		if bestD <= ix.lowerBound(lat, lon, qr, qc, r) {
			break
		}
	}
	return best, bestD
}

func (ix *Index) scanRing(qr, qc, r int, lat, lon float64, best *uint32, bestD *float64) {
	visit := func(row, col int) {
		if row < 0 || row >= ix.rows || col < 0 || col >= ix.cols {
			return
		}
		c := row*ix.cols + col
		for _, v := range ix.cellNodes[ix.cellStart[c]:ix.cellStart[c+1]] {
			d := geo.HaversineMeters(lat, lon, ix.lat[v], ix.lon[v])
			if d < *bestD || (d == *bestD && v < *best) {
				*best, *bestD = v, d
			}
		}
	}
	if r == 0 {
		visit(qr, qc)
		return
	}
	for col := qc - r; col <= qc+r; col++ {
		visit(qr-r, col)
		visit(qr+r, col)
	}
	for row := qr - r + 1; row <= qr+r-1; row++ {
		visit(row, qc-r)
		visit(row, qc+r)
	}
}

// lowerBound is the minimum possible distance (meters) from the query point
// to any cell outside the box of rings 0..r. See Nearest for the geometry.
func (ix *Index) lowerBound(lat, lon float64, qr, qc, r int) float64 {
	const rad = math.Pi / 180
	south := ix.minLat + float64(qr-r)*ix.cellLat
	north := ix.minLat + float64(qr+r+1)*ix.cellLat
	west := ix.minLon + float64(qc-r)*ix.cellLon
	east := ix.minLon + float64(qc+r+1)*ix.cellLon
	dPhi := math.Min(lat-south, north-lat) * rad
	dLam := math.Min(lon-west, east-lon) * rad
	if dPhi < 0 || dLam < 0 {
		return 0 // query point not inside the box (cannot happen; be safe)
	}
	byLat := geo.EarthRadiusMeters * dPhi
	var byLon float64
	if dLam < math.Pi/2 {
		byLon = geo.EarthRadiusMeters * math.Asin(math.Cos(lat*rad)*math.Sin(dLam))
	} else {
		// Beyond 90 degrees of longitude the closest point of the bounding
		// meridian is the nearer pole.
		byLon = geo.EarthRadiusMeters * (math.Pi/2 - math.Abs(lat*rad))
	}
	return math.Min(byLat, byLon)
}

// BruteForce scans every node; it is the reference for tests and benchmarks.
func BruteForce(lat, lon []float64, qLat, qLon float64) (node uint32, distMeters float64) {
	best, bestD := uint32(0), math.Inf(1)
	for v := range lat {
		d := geo.HaversineMeters(qLat, qLon, lat[v], lon[v])
		if d < bestD {
			best, bestD = uint32(v), d
		}
	}
	return best, bestD
}
