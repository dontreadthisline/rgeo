package geo

import (
	"math"

	"github.com/golang/geo/s1"
	"github.com/golang/geo/s2"
)

// EarthRadiusM 球面平均地球半径（米）。全库统一球面度量（见设计文档 §2 球面论证）。
const EarthRadiusM = 6371008.8

// CoverOptions RegionCoverer 参数。
type CoverOptions struct {
	MinLevel int
	MaxLevel int
	MaxCells int
}

// RadiusToLevel 查询半径 → cover level（design §4.2：
// level = 16 - floor(log2(radius/100))，clamp [12,17]）。
func RadiusToLevel(radiusM float64) int {
	if radiusM <= 0 {
		radiusM = 100
	}
	level := 16 - int(math.Floor(math.Log2(radiusM/100.0)))
	if level < 12 {
		level = 12
	}
	if level > 17 {
		level = 17
	}
	return level
}

// CoverPrefixes 对以 为圆心、radiusM 为半径的球面圆生成 covering cell key 前缀。
// cover 是超集（格子罩圆必多召回），精度由精筛收口。
func CoverPrefixes(lng, lat, radiusM float64, o CoverOptions) []string {
	center := s2.PointFromLatLng(s2.LatLngFromDegrees(lat, lng))
	cap := s2.CapFromCenterAngle(center, s1.Angle(radiusM/EarthRadiusM))
	rc := s2.RegionCoverer{
		MinLevel: o.MinLevel,
		MaxLevel: o.MaxLevel,
		LevelMod: 1,
		MaxCells: o.MaxCells,
	}
	cells := rc.Covering(cap)
	keys := make([]string, 0, len(cells))
	seen := make(map[string]struct{}, len(cells))
	for _, c := range cells {
		k := CellKey(c)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		keys = append(keys, k)
	}
	return keys
}

// RectCoveringKeys 生成覆盖整个多边形外包框（所有环的经纬度包围盒）的 cell keys。
// 用外包框而非多边形本体的 covering：免环向性处理，是严格超集，精筛收口。
// 用于 AOI/admin covering 的离线预计算（design §4.3/§5.2）。
func RectCoveringKeys(mp MultiPolygon, o CoverOptions) []string {
	rect := s2.EmptyRect()
	for _, poly := range mp {
		for _, ring := range poly {
			for _, pt := range ring {
				rect = rect.AddPoint(s2.LatLngFromDegrees(pt[1], pt[0]))
			}
		}
	}
	if rect.IsEmpty() {
		return nil
	}
	rc := s2.RegionCoverer{
		MinLevel: o.MinLevel,
		MaxLevel: o.MaxLevel,
		LevelMod: 1,
		MaxCells: o.MaxCells,
	}
	cells := rc.Covering(rect)
	keys := make([]string, 0, len(cells))
	seen := make(map[string]struct{}, len(cells))
	for _, c := range cells {
		k := CellKey(c)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		keys = append(keys, k)
	}
	return keys
}
