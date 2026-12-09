package geo

import "math"

// Pt 经纬度点 [lng, lat]。
type Pt = [2]float64

// Ring 闭合环（首尾点重复或省略均可，处理时自动容错）。
type Ring = []Pt

// Polygon 单个多边形：ring[0] 外环，其余为洞。
type Polygon = []Ring

// MultiPolygon 多多边形（含飞地）。
type MultiPolygon = []Polygon

// PointInPolygonLngLat 射线法（even-odd）点在多边形判定，经纬度平面坐标。
// lon/lat → x/y 是同胚映射，包含关系与球面一致（中国区域不跨反子午线）。
// 边界上的点判为在内。
func PointInPolygonLngLat(lng, lat float64, poly Polygon) bool {
	inside := false
	for _, ring := range poly {
		n := len(ring)
		if n < 3 {
			continue
		}
		// 自动闭合
		x0, y0 := ring[n-1][0], ring[n-1][1]
		if ring[0][0] == x0 && ring[0][1] == y0 {
			n--
		}
		if n < 3 {
			continue
		}
		for i := 0; i < n; i++ {
			x1, y1 := ring[i][0], ring[i][1]
			x2, y2 := ring[(i+1)%n][0], ring[(i+1)%n][1]
			if pointOnSegment(lng, lat, x1, y1, x2, y2) {
				return true
			}
			if (y1 > lat) != (y2 > lat) {
				// 水平射线与边求交
				xint := x1 + (lat-y1)*(x2-x1)/(y2-y1)
				if lng < xint {
					inside = !inside
				}
			}
		}
	}
	return inside
}

func pointOnSegment(px, py, x1, y1, x2, y2 float64) bool {
	if (px == x1 && py == y1) || (px == x2 && py == y2) {
		return true
	}
	// 共线且在包围盒内
	cross := (x2-x1)*(py-y1) - (y2-y1)*(px-x1)
	if math.Abs(cross) > 1e-12 {
		return false
	}
	return px >= math.Min(x1, x2)-1e-12 && px <= math.Max(x1, x2)+1e-12 &&
		py >= math.Min(y1, y2)-1e-12 && py <= math.Max(y1, y2)+1e-12
}

// PointInMulti 任意子多边形命中即在内。
func PointInMulti(lng, lat float64, mp MultiPolygon) bool {
	for _, poly := range mp {
		if PointInPolygonLngLat(lng, lat, poly) {
			return true
		}
	}
	return false
}

// PolygonAreaApprox 多边形近似面积（km²，shoelace + cos 纬度加权），
// 仅用于同级多命中时的"取面积最小"排序（design §5.4），不要求精确。
func PolygonAreaApprox(mp MultiPolygon) float64 {
	var total float64
	for _, poly := range mp {
		if len(poly) == 0 {
			continue
		}
		ring := poly[0]
		n := len(ring)
		if n < 3 {
			continue
		}
		latRef := 0.0
		for _, pt := range ring {
			latRef += pt[1]
		}
		latRef /= float64(n)
		var s float64
		for i := 0; i < n; i++ {
			x1, y1 := ring[i][0], ring[i][1]
			x2, y2 := ring[(i+1)%n][0], ring[(i+1)%n][1]
			s += x1*y2 - x2*y1
		}
		// 度² → km²：经度乘 cos(lat) 再乘 111.32km/deg
		total += math.Abs(s) * 0.5 * math.Cos(deg2rad(latRef)) * 111.32 * 111.32
	}
	return total
}

// PointPolygonDistanceMeters 点到多边形边界（全部环）的最近距离（米，局部平面近似）。
// 点在多边形内时返回 0。
func PointPolygonDistanceMeters(lng, lat float64, mp MultiPolygon) float64 {
	if PointInMulti(lng, lat, mp) {
		return 0
	}
	best := math.Inf(1)
	plane := newLocalPlane(lng, lat)
	for _, poly := range mp {
		for _, ring := range poly {
			n := len(ring)
			if n < 2 {
				continue
			}
			closed := ring[0][0] == ring[n-1][0] && ring[0][1] == ring[n-1][1]
			m := n
			if closed {
				m--
			}
			for i := 0; i < m; i++ {
				a := ring[i]
				b := ring[(i+1)%m]
				d := segmentDistancePlane(plane, a, b)
				if d < best {
					best = d
				}
			}
		}
	}
	if math.IsInf(best, 1) {
		return math.Inf(1)
	}
	return best
}

// segmentDistancePlane 平面坐标系下原点到线段 [a,b] 的距离。
func segmentDistancePlane(plane localPlane, a, b Pt) float64 {
	ax, ay := plane.toXY(a[0], a[1])
	bx, by := plane.toXY(b[0], b[1])
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(ax, ay)
	}
	t := -(ax*dx + ay*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	cx, cy := ax+t*dx, ay+t*dy
	return math.Hypot(cx, cy)
}

// PolylineBounds 折线经纬度包围盒。
func PolylineBounds(pl []Pt) (minLng, minLat, maxLng, maxLat float64) {
	if len(pl) == 0 {
		return
	}
	minLng, minLat, maxLng, maxLat = pl[0][0], pl[0][1], pl[0][0], pl[0][1]
	for _, p := range pl[1:] {
		if p[0] < minLng {
			minLng = p[0]
		}
		if p[0] > maxLng {
			maxLng = p[0]
		}
		if p[1] < minLat {
			minLat = p[1]
		}
		if p[1] > maxLat {
			maxLat = p[1]
		}
	}
	return
}
