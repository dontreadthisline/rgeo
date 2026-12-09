package geo

import (
	"math"
	"math/rand"
	"testing"

	"github.com/golang/geo/s2"
)

// newDeterministicRand 固定种子随机源，保证测试可复现。
func newDeterministicRand(seed int64) *rand.Rand {
	return rand.New(rand.NewSource(seed))
}

// samplePointAtBearing 从 center 沿给定方位角走给定的球面角距离，返回终点（单位球）。
func samplePointAtBearing(center s2.Point, bearing, angularDist float64) s2.Point {
	lat1 := math.Asin(center.Z)
	lng1 := math.Atan2(center.Y, center.X)
	sinLat1, cosLat1 := math.Sin(lat1), math.Cos(lat1)
	sinD, cosD := math.Sin(angularDist), math.Cos(angularDist)

	lat2 := math.Asin(sinLat1*cosD + cosLat1*sinD*math.Cos(bearing))
	lng2 := lng1 + math.Atan2(math.Sin(bearing)*sinD*cosLat1, cosD-sinLat1*math.Sin(lat2))
	return s2.PointFromLatLng(s2.LatLngFromDegrees(lat2*180/math.Pi, lng2*180/math.Pi))
}

func TestHaversineKnown(t *testing.T) {
	// 赤道上 1 度 ≈ 111.195 km
	d := HaversineMeters(0, 0, 1, 0)
	if math.Abs(d-111195) > 50 {
		t.Fatalf("equator 1deg = %.1f m", d)
	}
	// 对跖点 ≈ 半周长
	d = HaversineMeters(0, 0, 180, 0)
	if math.Abs(d-math.Pi*EarthRadiusM) > 1 {
		t.Fatalf("antipodal = %.1f m", d)
	}
}

func TestProjectPointToPolyline(t *testing.T) {
	// 水平直线：查询点在垂足处
	pl := [][2]float64{{116.0, 39.0}, {116.1, 39.0}}
	// 投影点在 (116.05, 39.0)，查询点 (116.05, 39.001) 约 111m
	r := ProjectPointToPolyline(116.05, 39.001, pl)
	if math.Abs(r.Dist-111.2) > 3 {
		t.Fatalf("dist = %.2f, want ~111.2", r.Dist)
	}
	if math.Abs(r.T-0.5) > 1e-6 {
		t.Fatalf("t = %f, want 0.5", r.T)
	}

	// 超出折线端点 → 端点距离
	r = ProjectPointToPolyline(115.9, 39.0, pl)
	if r.T != 0 {
		t.Fatalf("t = %f, want 0", r.T)
	}

	// 弧长参数化：两段不等长折线（第一段沿纬度 ~866m，第二段沿经度 ~1113m），
	// 点在第二段中点上方。T 应为 (866+556.6)/(866+1113.2) ≈ 0.7186，
	// 而非顶点均匀参数化的 0.75——这正是弧长参数化的正确性。
	pl3 := [][2]float64{{116.0, 39.0}, {116.01, 39.0}, {116.01, 39.01}}
	r = ProjectPointToPolyline(116.01, 39.005, pl3)
	if math.Abs(r.T-0.7186) > 0.005 {
		t.Fatalf("t = %f, want ~0.7186 (arc-length)", r.T)
	}
}

func TestPointInPolygon(t *testing.T) {
	square := Polygon{
		{{116.0, 39.0}, {117.0, 39.0}, {117.0, 40.0}, {116.0, 40.0}},
	}
	if !PointInPolygonLngLat(116.5, 39.5, square) {
		t.Fatal("center should be inside")
	}
	if PointInPolygonLngLat(118.0, 39.5, square) {
		t.Fatal("outside point should be outside")
	}
	// 边界点判在内
	if !PointInPolygonLngLat(116.5, 40.0, square) {
		t.Fatal("boundary point should count as inside")
	}

	// 带洞：洞内为外
	withHole := Polygon{
		{{116.0, 39.0}, {117.0, 39.0}, {117.0, 40.0}, {116.0, 40.0}},
		{{116.4, 39.4}, {116.6, 39.4}, {116.6, 39.6}, {116.4, 39.6}},
	}
	if PointInPolygonLngLat(116.5, 39.5, withHole) {
		t.Fatal("hole point should be outside")
	}
	if !PointInPolygonLngLat(116.2, 39.5, withHole) {
		t.Fatal("annulus point should be inside")
	}

	// 多多边形（飞地）
	mp := MultiPolygon{square, {{{118.0, 41.0}, {118.5, 41.0}, {118.5, 41.5}, {118.0, 41.5}}}}
	if !PointInMulti(118.2, 41.2, mp) {
		t.Fatal("enclave point should be inside")
	}
}

func TestPointPolygonDistance(t *testing.T) {
	square := MultiPolygon{{{{116.0, 39.0}, {117.0, 39.0}, {117.0, 40.0}, {116.0, 40.0}}}}
	// 内部 → 0
	if d := PointPolygonDistanceMeters(116.5, 39.5, square); d != 0 {
		t.Fatalf("inside dist = %f", d)
	}
	// 外部：从 (116.5, 40.01) 到上边界 40.0 ≈ 1112m
	d := PointPolygonDistanceMeters(116.5, 40.01, square)
	if math.Abs(d-1112) > 15 {
		t.Fatalf("outside dist = %.1f, want ~1112", d)
	}
}
