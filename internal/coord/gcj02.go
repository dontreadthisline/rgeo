// Package coord 提供 GCJ-02（火星坐标）与 WGS-84 的互转。
// 主流程第①步入口统一转 WGS84；DataV 行政边界导入期同样使用（design §5.1/§8）。
package coord

import "math"

const (
	// a Krasovsky 椭球长半轴（米）。
	a = 6378245.0
	// ee Krasovsky 椭球第一偏心率的平方。
	ee = 0.00669342162296594323
)

// OutOfChina 粗略判断坐标是否在中国大陆范围外（范围外无偏移，原样返回）。
func OutOfChina(lng, lat float64) bool {
	return lng < 72.004 || lng > 137.8347 || lat < 0.8293 || lat > 55.8271
}

func transformLat(x, y float64) float64 {
	ret := -100.0 + 2.0*x + 3.0*y + 0.2*y*y + 0.1*x*y + 0.2*math.Sqrt(math.Abs(x))
	ret += (20.0*math.Sin(6.0*x*math.Pi) + 20.0*math.Sin(2.0*x*math.Pi)) * 2.0 / 3.0
	ret += (20.0*math.Sin(math.Pi*y) + 40.0*math.Sin(y/3.0*math.Pi)) * 2.0 / 3.0
	ret += (160.0*math.Sin(y/12.0*math.Pi) + 320.0*math.Sin(y*math.Pi/30.0)) * 2.0 / 3.0
	return ret
}

func transformLng(x, y float64) float64 {
	ret := 300.0 + x + 2.0*y + 0.1*x*x + 0.1*x*y + 0.1*math.Sqrt(math.Abs(x))
	ret += (20.0*math.Sin(6.0*x*math.Pi) + 20.0*math.Sin(2.0*x*math.Pi)) * 2.0 / 3.0
	ret += (20.0*math.Sin(math.Pi*x) + 40.0*math.Sin(x/3.0*math.Pi)) * 2.0 / 3.0
	ret += (150.0*math.Sin(x/12.0*math.Pi) + 300.0*math.Sin(x/30.0*math.Pi)) * 2.0 / 3.0
	return ret
}

func delta(lng, lat float64) (dLng, dLat float64) {
	dLat = transformLat(lng-105.0, lat-35.0)
	dLng = transformLng(lng-105.0, lat-35.0)
	radLat := lat / 180.0 * math.Pi
	magic := math.Sin(radLat)
	magic = 1 - ee*magic*magic
	sqrtMagic := math.Sqrt(magic)
	dLat = (dLat * 180.0) / ((a * (1 - ee)) / (magic * sqrtMagic) * math.Pi)
	dLng = (dLng * 180.0) / (a / sqrtMagic * math.Cos(radLat) * math.Pi)
	return
}

// WGS84ToGCJ02 WGS84 → GCJ02。范围外原样返回。
func WGS84ToGCJ02(lng, lat float64) (float64, float64) {
	if OutOfChina(lng, lat) {
		return lng, lat
	}
	dLng, dLat := delta(lng, lat)
	return lng + dLng, lat + dLat
}

// GCJ02ToWGS84 GCJ02 → WGS84（迭代法，误差 < 1e-6 度）。范围外原样返回。
func GCJ02ToWGS84(lng, lat float64) (float64, float64) {
	if OutOfChina(lng, lat) {
		return lng, lat
	}
	wgsLng, wgsLat := lng, lat
	for i := 0; i < 6; i++ {
		gLng, gLat := WGS84ToGCJ02(wgsLng, wgsLat)
		wgsLng += lng - gLng
		wgsLat += lat - gLat
	}
	return wgsLng, wgsLat
}

// ToWGS84 便捷入口：按声明的输入坐标系归一到 WGS84。
func ToWGS84(lng, lat float64, coordType string) (float64, float64) {
	switch coordType {
	case "gcj02", "GCJ02":
		return GCJ02ToWGS84(lng, lat)
	default: // wgs84
		return lng, lat
	}
}
