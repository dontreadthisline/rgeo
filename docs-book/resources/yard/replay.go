// Run from the repository root. The synthetic scene is in metres.
// This program models the two SQL predicates in memory, not the database.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/golang/geo/s2"
	"rgeo/internal/entity"
	"rgeo/internal/geo"
	"rgeo/internal/rank"
)

const deg = 180 / math.Pi / geo.EarthRadiusM

var cosine = math.Cos(40 * math.Pi / 180)

func ll(x, y float64) geo.Pt { return geo.Pt{116 + x*deg/cosine, 40 + y*deg} }
func box(x, y float64) geo.Ring {
	return geo.Ring{ll(-x, -y), ll(x, -y), ll(x, y), ll(-x, y), ll(-x, -y)}
}
func key(p geo.Pt) string     { return geo.LeafKey(p[0], p[1]) }
func round(v float64) float64 { return math.Round(v*1e6) / 1e6 }

type result struct {
	Keys       []string
	Hits       []int
	Order      []int
	Confidence int
}
type frame struct {
	Leaf   string
	Inside bool
	D, S   [4]float64
	R      map[int]result
}
type book struct {
	Index  [4][]string
	Cells  map[string][][2]float64
	Frames map[int]frame
}

func match(k string, prefixes []string) bool {
	for _, p := range prefixes {
		if k >= p && k < geo.NextKey(p) {
			return true
		}
		if len(k) >= 9 && len(k) <= len(p) && p[:len(k)] == k {
			return true
		}
	}
	return false
}

// Sample emits a complete, small import directory without touching an existing dataset.
func sample(dir string, yard geo.MultiPolygon, shop, door geo.Pt, street []geo.Pt) {
	if err := os.Mkdir(dir, 0755); err != nil {
		panic(err)
	}
	type row = map[string]any
	write := func(file string, r row) {
		b, err := json.Marshal(r)
		if err != nil {
			panic(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), append(b, '\n'), 0644); err != nil {
			panic(err)
		}
	}
	write("pois.ndjson", row{"osm_type": "n", "osm_id": 1, "name": "书亭", "class": "shop", "lng": shop[0], "lat": shop[1], "tags": row{}, "address_parts": row{}})
	write("addrs.ndjson", row{"osm_type": "n", "osm_id": 2, "name": "东街 8 号", "class": "addr", "lng": door[0], "lat": door[1], "tags": row{}, "address_parts": row{"housenumber": "8", "street": "东街"}})
	write("streets.ndjson", row{"osm_type": "w", "osm_id": 3, "name": "东街", "class": "residential", "polyline": street})
	write("aois.ndjson", row{"osm_type": "r", "osm_id": 4, "name": "市场", "class": "marketplace", "center": ll(0, 0), "polygons": yard})
	district := func(name string, id int, l, r float64) row {
		ring := geo.Ring{ll(l, -150), ll(r, -150), ll(r, 150), ll(l, 150), ll(l, -150)}
		return row{"type": "Feature", "properties": row{"name": name, "level": "district", "adcode": id}, "geometry": row{"type": "Polygon", "coordinates": geo.Polygon{ring}}}
	}
	write("admin.geojson", row{"type": "FeatureCollection", "features": []row{district("西区", 990101, -140, 0), district("东区", 990102, 0, 180)}})
}

func main() {
	yard := geo.MultiPolygon{{box(60, 54), box(20, 30)}}
	shop, door := ll(-6, 0), ll(68, 0)
	street := []geo.Pt{ll(84, -120), ll(84, 120)}
	if len(os.Args) == 2 {
		sample(os.Args[1], yard, shop, door, street)
		return
	}
	b := book{Cells: map[string][][2]float64{}, Frames: map[int]frame{}}
	b.Index[0] = geo.RectCoveringKeys(yard, geo.CoverOptions{MinLevel: 8, MaxLevel: 15, MaxCells: 16})
	b.Index[1] = []string{key(shop)}
	b.Index[2] = []string{key(door)}
	for _, p := range geo.SamplePolyline(street, 80) {
		k := key(p)
		a := b.Index[3]
		if len(a) == 0 || a[len(a)-1] != k {
			b.Index[3] = append(a, k)
		}
	}
	save := func(k string) {
		if _, ok := b.Cells[k]; ok {
			return
		}
		id, ok := geo.ParseKey(k)
		if !ok {
			panic(k)
		}
		c := s2.CellFromCellID(id)
		for i := 0; i < 4; i++ {
			p := s2.LatLngFromPoint(c.Vertex(i))
			b.Cells[k] = append(b.Cells[k], [2]float64{round((p.Lng.Degrees() - 116) * cosine / deg), round((p.Lat.Degrees() - 40) / deg)})
		}
	}
	for _, k := range b.Index[0] {
		save(k)
	}
	for x := -120; x <= 120; x++ {
		p := ll(float64(x), 0)
		f := frame{Leaf: key(p), Inside: geo.PointInMulti(p[0], p[1], yard), R: map[int]result{}}
		f.D = [4]float64{geo.PointPolygonDistanceMeters(p[0], p[1], yard), geo.HaversineMeters(p[0], p[1], shop[0], shop[1]), geo.HaversineMeters(p[0], p[1], door[0], door[1]), geo.ProjectPointToPolyline(p[0], p[1], street).Dist}
		c := []entity.Candidate{{EType: entity.ETypeAOI, InContour: f.Inside}, {EType: entity.ETypePOI}, {EType: entity.ETypeAddr}, {EType: entity.ETypeStreet}}
		params := rank.DefaultParams()
		for i := range c {
			c[i].Dist = f.D[i]
			c[i].EntityID = int64(i)
			f.S[i] = round(rank.Score(&c[i], params))
		}
		for _, r := range []int{15, 40, 100} {
			pad := float64(r + 80)
			level := geo.RadiusToLevel(pad)
			row := result{Keys: geo.CoverPrefixes(p[0], p[1], pad, geo.CoverOptions{MinLevel: level - 2, MaxLevel: level, MaxCells: 8}), Order: []int{}, Hits: make([]int, 4)}
			for _, k := range row.Keys {
				save(k)
			}
			var kept []entity.Candidate
			for _, i := range []int{1, 2, 0, 3} {
				for _, k := range b.Index[i] {
					if match(k, row.Keys) {
						row.Hits[i]++
					}
				}
				if f.D[i] <= float64(r) {
					if row.Hits[i] == 0 {
						panic(fmt.Sprintf("miss x=%d r=%d i=%d", x, r, i))
					}
					kept = append(kept, c[i])
				}
			}
			for j, v := range rank.Rank(kept, params, 10) {
				row.Order = append(row.Order, int(v.EntityID))
				if j == 0 {
					row.Confidence = rank.Confidence(&v)
				}
			}
			if len(kept) == 0 {
				row.Confidence = 1
			}
			f.R[r] = row
		}
		for i := range f.D {
			f.D[i] = round(f.D[i])
		}
		b.Frames[x] = f
	}
	// Print a trace independently of the JS packaging.
	fmt.Fprintln(os.Stderr, "index", b.Index)
	for _, x := range []int{0, 19, 20, 21, 60, 61, 68, 84, 115} {
		f := b.Frames[x]
		row := f.R[100]
		sort.Strings(row.Keys)
		fmt.Fprintln(os.Stderr, x, f.Leaf, f.Inside, f.D, f.S, row)
	}
	fmt.Print("window.yardData=")
	if err := json.NewEncoder(os.Stdout).Encode(b); err != nil {
		panic(err)
	}
}
