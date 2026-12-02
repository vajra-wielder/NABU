package fulltext

import (
	"math/rand"
	"sort"
	"testing"
	"time"
)

// The grid finds exactly the places measuring every one finds.
func TestNearestAsEveryPlace(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	var geo []geoRec
	for i := 0; i < 20000; i++ {
		lat, lon := rng.Float64()*180-90, rng.Float64()*360-180
		if i%3 == 0 { // clusters, as places are
			lat, lon = 51.5+rng.NormFloat64(), -0.1+rng.NormFloat64()
		}
		geo = append(geo, geoRec{uint32(i), float32(lat), float32(lon)})
	}
	g := newPlaceGrid(geo)
	points := [][2]float64{{51.5, -0.1}, {89.9, 10}, {-89.95, 170}, {0, 179.9}, {0, -179.9}, {10, 0}}
	for i := 0; i < 100; i++ {
		points = append(points, [2]float64{rng.Float64()*180 - 90, rng.Float64()*360 - 180})
	}
	for _, p := range points {
		got := g.nearest(p[0], p[1], 9)
		all := make([]near, 0, len(geo))
		for _, r := range geo {
			all = append(all, near{r, haversine(p[0], p[1], float64(r.lat), float64(r.lon))})
		}
		sort.Slice(all, func(i, j int) bool { return all[i].km < all[j].km })
		for i := range got {
			if got[i].km != all[i].km {
				t.Fatalf("at %v, place %d: %v km, every place says %v km", p, i, got[i].km, all[i].km)
			}
		}
	}
	// Few places: all of them.
	if n := newPlaceGrid(geo[:3]).nearest(0, 0, 9); len(n) != 3 {
		t.Fatalf("%d of 3", len(n))
	}
}

func TestNearestIsQuick(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	geo := make([]geoRec, 1300000)
	for i := range geo {
		geo[i] = geoRec{uint32(i), float32(rng.NormFloat64()*15 + 45), float32(rng.NormFloat64() * 40)}
	}
	g := newPlaceGrid(geo)
	start := time.Now()
	for i := 0; i < 100; i++ {
		g.nearest(rng.NormFloat64()*15+45, rng.NormFloat64()*40, 9)
	}
	if per := time.Since(start) / 100; per > 20*time.Millisecond {
		t.Fatalf("%v a search", per)
	} else {
		t.Logf("%v a search among 1.3 million places", per)
	}
}
