package coord

import (
	"math"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	points := []struct{ lng, lat float64 }{
		{116.397, 39.909},  // 北京
		{121.473, 31.230},  // 上海
		{113.264, 23.129},  // 广州
		{104.065, 30.659},  // 成都
		{87.617, 43.792},   // 乌鲁木齐
	}
	for _, p := range points {
		gLng, gLat := WGS84ToGCJ02(p.lng, p.lat)
		// 偏移量应在几十到几百米量级
		d := math.Hypot(gLng-p.lng, gLat-p.lat) * 111320.0
		if d < 50 || d > 800 {
			t.Fatalf("offset out of range: %.1f m at (%v,%v)", d, p.lng, p.lat)
		}
		// 反向迭代应收敛回原点（< 1cm 量级）
		wLng, wLat := GCJ02ToWGS84(gLng, gLat)
		if math.Abs(wLng-p.lng) > 1e-7 || math.Abs(wLat-p.lat) > 1e-7 {
			t.Fatalf("roundtrip error: (%.9f, %.9f)", wLng-p.lng, wLat-p.lat)
		}
	}
}

func TestOutOfChina(t *testing.T) {
	if _, _ = WGS84ToGCJ02(-0.1276, 51.5073); false {
		t.Fatal("unreachable")
	}
	gLng, gLat := WGS84ToGCJ02(-0.1276, 51.5073) // 伦敦
	if gLng != -0.1276 || gLat != 51.5073 {
		t.Fatal("outside China should be identity")
	}
}

func TestToWGS84(t *testing.T) {
	wgsLng, wgsLat := WGS84ToGCJ02(116.397, 39.909)
	// 输入声明为 gcj02 时应转回 wgs 原值
	lng, lat := ToWGS84(wgsLng, wgsLat, "gcj02")
	if math.Abs(lng-116.397) > 1e-7 || math.Abs(lat-39.909) > 1e-7 {
		t.Fatalf("ToWGS84(gcj02) = (%v,%v)", lng, lat)
	}
	// wgs84 声明应原样
	lng, lat = ToWGS84(116.397, 39.909, "wgs84")
	if lng != 116.397 || lat != 39.909 {
		t.Fatal("ToWGS84(wgs84) should be identity")
	}
}
