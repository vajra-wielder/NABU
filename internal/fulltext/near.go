package fulltext

import (
	"math"
	"sort"
)

// Places nearby: the places are kept sorted into a grid of cells half a
// degree on each side, and a search looks at the cells around the point,
// ring by ring, until no place further out can be nearer than the ones
// found. Measuring the distance to every place took half a second on
// English (1.3 million places) for each article with coordinates.

const (
	cellDeg  = 0.5
	gridRows = 360 // latitude -90..90
	gridCols = 720 // longitude -180..180
)

type placeGrid struct {
	recs  []geoRec // sorted by cell
	start []uint32 // where each cell's places start in recs; gridRows*gridCols+1
}

func cellOf(lat, lon float64) (int, int) {
	row := int((lat + 90) / cellDeg)
	col := int((lon + 180) / cellDeg)
	if row < 0 {
		row = 0
	} else if row >= gridRows {
		row = gridRows - 1
	}
	return row, wrapCol(col)
}

// wrapCol is column c around the globe: east of 180° is -180° again.
func wrapCol(c int) int {
	c %= gridCols
	if c < 0 {
		c += gridCols
	}
	return c
}

func newPlaceGrid(geo []geoRec) *placeGrid {
	g := &placeGrid{recs: make([]geoRec, len(geo)), start: make([]uint32, gridRows*gridCols+1)}
	cells := make([]int32, len(geo))
	for i, p := range geo {
		r, c := cellOf(float64(p.lat), float64(p.lon))
		cells[i] = int32(r*gridCols + c)
		g.start[cells[i]+1]++
	}
	for i := 1; i < len(g.start); i++ {
		g.start[i] += g.start[i-1]
	}
	next := append([]uint32(nil), g.start[:len(g.start)-1]...)
	for i, p := range geo {
		g.recs[next[cells[i]]] = p
		next[cells[i]]++
	}
	return g
}

type near struct {
	rec geoRec
	km  float64
}

// nearest returns the k places nearest to lat, lon, nearest first.
func (g *placeGrid) nearest(lat, lon float64, k int) []near {
	var best []near
	add := func(p geoRec) {
		km := haversine(lat, lon, float64(p.lat), float64(p.lon))
		if len(best) == k && km >= best[k-1].km {
			return
		}
		i := sort.Search(len(best), func(i int) bool { return best[i].km > km })
		best = append(best, near{})
		copy(best[i+1:], best[i:])
		best[i] = near{p, km}
		if len(best) > k {
			best = best[:k]
		}
	}
	cell := func(r, c int) {
		if r < 0 || r >= gridRows {
			return
		}
		i := r*gridCols + wrapCol(c)
		for _, p := range g.recs[g.start[i]:g.start[i+1]] {
			add(p)
		}
	}
	r0, c0 := cellOf(lat, lon)
	// Rings up to half the columns never visit a cell twice.
	for r := 0; r < gridCols/2; r++ {
		if r == 0 {
			cell(r0, c0)
		} else {
			for c := c0 - r; c <= c0+r; c++ {
				cell(r0-r, c)
				cell(r0+r, c)
			}
			for row := r0 - r + 1; row <= r0+r-1; row++ {
				cell(row, c0-r)
				cell(row, c0+r)
			}
		}
		if len(best) < k {
			continue
		}
		// Every place not yet looked at is at least r cells away: r half
		// degrees of latitude, or of longitude at a latitude no higher
		// than the band reached.
		latKm := float64(r) * cellDeg * math.Pi / 180 * earthKm
		phi := math.Min(90, math.Abs(lat)+float64(r+1)*cellDeg) * math.Pi / 180
		dl := math.Min(180, float64(r)*cellDeg) * math.Pi / 180
		lonKm := 2 * earthKm * math.Asin(math.Min(1, math.Cos(phi)*math.Sin(dl/2)))
		if best[k-1].km <= math.Min(latKm, lonKm) {
			return best
		}
	}
	// Few places, or near a pole: look at them all.
	best = best[:0]
	for _, p := range g.recs {
		add(p)
	}
	return best
}
