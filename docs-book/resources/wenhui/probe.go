// Run against the dedicated Wenhui Road example database. Read-only.
package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"sort"
	"time"

	"rgeo/internal/coord"
	"rgeo/internal/entity"
	"rgeo/internal/geo"
	"rgeo/internal/rank"
	"rgeo/internal/recall"
	"rgeo/internal/rgeo"
	"rgeo/internal/storage"
)

const x, y = 120.15917, 30.2832

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// Match the ranges and exact keys in recall.Recall. Keep SQL row counts
// separate from the final results of the unmodified service.
func scan(ctx context.Context, db *storage.DB, x, y, r float64) {
	l := geo.RadiusToLevel(r + 80)
	p := geo.CoverPrefixes(x, y, r+80, geo.CoverOptions{MinLevel: l - 2, MaxLevel: l, MaxCells: 8})
	ranges := make([][2]string, 0, len(p))
	ancestors := map[string]bool{}
	for _, k := range p {
		ranges = append(ranges, [2]string{k, geo.NextKey(k)})
		for _, a := range geo.AncestorKeys(k) {
			if geo.LevelOf(a) >= 8 {
				ancestors[a] = true
			}
		}
	}
	var keys []string
	for k := range ancestors {
		keys = append(keys, k)
	}
	rows, e := db.RecallScan(ctx, ranges, keys)
	must(e)
	only, e := db.RecallScan(ctx, ranges, nil)
	must(e)
	distinct := map[[2]int64]bool{}
	var hits []string
	for _, v := range rows {
		distinct[[2]int64{int64(v.EType), v.EntityID}] = true
		hits = append(hits, fmt.Sprintf("%d/%d %s", v.EType, v.EntityID, v.CellKey))
	}
	fmt.Printf("r=%g prefixes=%d ancestors=%d rangesOnly=%d rows=%d objects=%d\n", r, len(p), len(keys), len(only), len(rows), len(distinct))
	if r == 3 {
		// Identify the coverage key that would disappear without the ancestor branch.
		for _, v := range rows {
			present := false
			for _, o := range only {
				if v == o {
					present = true
					break
				}
			}
			if !present {
				fmt.Printf("ancestor only %d/%d %s\n", v.EType, v.EntityID, v.CellKey)
			}
		}
	}
	if r == 100 {
		sort.Strings(hits)
		fmt.Println("intervals", ranges)
		for _, h := range hits {
			fmt.Println(h)
		}
	}
}

// In this fixture all nine real objects are within 200 m. Reading the
// forward tables by ID avoids both S2 and SQL index predicates.
func verify(ctx context.Context, db *storage.DB, service *rgeo.Service, cfg rgeo.Config) {
	points, err := db.FetchPOIs(ctx, []int64{1, 2, 3, 4, 5, 6})
	must(err)
	roads, err := db.FetchStreets(ctx, []int64{1, 2})
	must(err)
	areas, err := db.FetchAOIs(ctx, []int64{1})
	must(err)
	if len(points) != 6 || len(roads) != 2 || len(areas) != 1 {
		panic("expected Wenhui fixture")
	}
	var all []entity.Candidate
	for _, p := range points {
		t := entity.ETypePOI
		if p.Class == "addr" {
			t = entity.ETypeAddr
		}
		d := geo.HaversineMeters(x, y, p.LatLng.Lng, p.LatLng.Lat)
		all = append(all, entity.Candidate{EntityID: p.ID, EType: t, POI: &p, Dist: d})
	}
	for _, s := range roads {
		pr := geo.ProjectPointToPolyline(x, y, s.Polyline)
		fmt.Println("road", s.OsmID, pr)
		all = append(all, entity.Candidate{EntityID: s.ID, EType: entity.ETypeStreet, Street: &s, Dist: pr.Dist})
	}
	for _, a := range areas {
		d := geo.PointPolygonDistanceMeters(x, y, a.Polygons)
		all = append(all, entity.Candidate{EntityID: a.ID, EType: entity.ETypeAOI, AOI: &a, Dist: d, InContour: geo.PointInMulti(x, y, a.Polygons)})
	}
	last := ""
	for r := 1; r <= 200; r++ {
		var kept []entity.Candidate
		for _, c := range all {
			if c.Dist <= float64(r) {
				kept = append(kept, c)
			}
		}
		want := rank.Rank(kept, cfg.RankParams, 10)
		got, err := service.Reverse(ctx, rgeo.ReverseRequest{Lng: x, Lat: y, Radius: float64(r), CoordType: "wgs84"})
		must(err)
		if len(want) == 0 {
			if len(got.Top) != 1 || got.Top[0].Type != "admin" {
				panic(fmt.Sprintf("fallback r=%d", r))
			}
		} else {
			if len(want) != len(got.Top) {
				panic(fmt.Sprintf("count r=%d", r))
			}
			for i, c := range want {
				v := got.Top[i]
				if c.EntityID != v.EntityID || c.EType.String() != v.Type || math.Abs(c.Score-v.Score) > 1e-9 {
					panic(fmt.Sprintf("rank r=%d i=%d", r, i))
				}
			}
		}
		state := fmt.Sprintf("%d %s/%d", len(kept), got.Top[0].Type, got.Top[0].EntityID)
		if state != last {
			fmt.Println("change", r, state)
			last = state
		}
	}
	fmt.Println("verified 200 integer radii")
}

func main() {
	dsn := os.Getenv("RGEO_PG_DSN")
	if dsn == "" {
		panic("set RGEO_PG_DSN to the example database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, e := storage.New(ctx, dsn)
	must(e)
	defer db.Close()
	cfg := rgeo.Config{
		DefaultRadius: 100, MaxRadius: 2000, DefaultMaxNum: 10, RankParams: rank.DefaultParams(),
		Recall: recall.Config{
			StreetSampleSpacing: 80, CoverMaxCells: 8, MaxCandidates: 200, AOIMinStoredLevel: 8,
		},
	}
	service := rgeo.New(db, cfg)
	reverse := func(a, b, r float64, detail bool) *rgeo.Result {
		v, err := service.Reverse(ctx, rgeo.ReverseRequest{Lng: a, Lat: b, Radius: r, CoordType: "wgs84"})
		must(err)
		fmt.Printf("%.9f %.9f r=%g n=%d top=%s confidence=%d district=%s\n", a, b, r, len(v.Top), v.Top[0].Name, v.Confidence, v.AdminChain.DeepestName())
		if detail {
			for _, c := range v.Top {
				fmt.Printf("  %s/%d %s d=%.6f S=%.6f inside=%v number=%s\n", c.Type, c.EntityID, c.Name, c.Distance, c.Score, c.InContour, c.Address["housenumber"])
			}
		}
		return v
	}
	gx, gy := coord.WGS84ToGCJ02(x, y)
	leaf := geo.LeafKey(x, y)
	adminHits, e := db.AdminCellLookup(ctx, geo.AncestorKeys(leaf))
	must(e)
	fmt.Printf("GCJ02 %.10f %.10f leaf %s admin %v\n", gx, gy, leaf, adminHits)
	for _, r := range []float64{1, 10, 15, 100, 200} {
		scan(ctx, db, x, y, r)
		reverse(x, y, r, r == 200)
	}
	verify(ctx, db, service, cfg)
	scan(ctx, db, 120.1600574, 30.2846188, 3)
	fmt.Println("segment", geo.ProjectPointToPolyline(x, y, []geo.Pt{{120.1606269, 30.283512}, {120.1577118, 30.2828854}}))
	for _, dy := range []float64{-0.00001, 0, 0.00001} {
		reverse(120.1600574, 30.2846188+dy, 3, true)
	}
	// Westward intersection of the district outline and the query parallel.
	admins, e := db.FetchAdmins(ctx, []int64{330105, 330106})
	must(e)
	west := math.Inf(-1)
	for _, a := range admins {
		fmt.Println(a.Rec.Name, geo.PolygonAreaApprox(a.Rings))
		if a.Rec.ID != 330105 {
			continue
		}
		for _, poly := range a.Rings {
			for _, ring := range poly {
				for i, u := range ring {
					v := ring[(i+1)%len(ring)]
					if (u[1] > y) != (v[1] > y) {
						cut := u[0] + (y-u[1])*(v[0]-u[0])/(v[1]-u[1])
						if cut < x && cut > west {
							west = cut
						}
					}
				}
			}
		}
	}
	if !math.IsInf(west, -1) {
		fmt.Printf("west %.15f\n", west)
		for _, dx := range []float64{-0.00001, 0, 0.00001} {
			for _, a := range admins {
				fmt.Print(a.Rec.Name, geo.PointInMulti(west+dx, y, a.Rings), " ")
			}
			reverse(west+dx, y, 1, false)
		}
	}
	cfg.EnableInterp = true
	service = rgeo.New(db, cfg)
	fmt.Println("interpolation enabled")
	reverse(x, y, 100, true)
	reverse(x, y, 10, true)
}
