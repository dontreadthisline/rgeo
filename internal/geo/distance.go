package geo

import "math"

// deg2rad 角度转弧度。
func deg2rad(d float64) float64 { return d * math.Pi / 180 }

// HaversineMeters 球面大圆距离（米），EarthRadiusM 口径。
func HaversineMeters(lng1, lat1, lng2, lat2 float64) float64 {
	phi1, phi2 := deg2rad(lat1), deg2rad(lat2)
	dPhi := deg2rad(lat2 - lat1)
	dLam := deg2rad(lng2 - lng1)
	sinDPhi := math.Sin(dPhi / 2)
	sinDLam := math.Sin(dLam / 2)
	a := sinDPhi*sinDPhi + math.Cos(phi1)*math.Cos(phi2)*sinDLam*sinDLam
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return EarthRadiusM * c
}

// localPlane 把经纬度投影到以 ref 为原点的局部平面（等距圆柱投影，米制）。
// 1km 尺度内误差厘米级，供线段/多边形距离运算使用。
type localPlane struct {
	originLatRad float64
	cosLat       float64
	lngRef       float64
	latRef       float64
}

func newLocalPlane(refLng, refLat float64) localPlane {
	return localPlane{
		originLatRad: deg2rad(refLat),
		cosLat:       math.Cos(deg2rad(refLat)),
		lngRef:       refLng,
		latRef:       refLat,
	}
}

// toXY 经纬度 → 局部平面坐标（米）。
func (p localPlane) toXY(lng, lat float64) (x, y float64) {
	mPerDeg := math.Pi * EarthRadiusM / 180
	x = (lng - p.lngRef) * mPerDeg * p.cosLat
	y = (lat - p.latRef) * mPerDeg
	return
}

// SamplePolyline 沿折线每 spacing 米等距采样（首点必取，末点保留），
// 供街道采样点入库（design §4.3，间距与召回 padding 配套 = review P0-3）。
func SamplePolyline(polyline [][2]float64, spacing float64) [][2]float64 {
	if len(polyline) < 2 || spacing <= 0 {
		if len(polyline) == 0 {
			return nil
		}
		return append([][2]float64{}, polyline...)
	}
	if len(polyline) == 1 {
		return append([][2]float64{}, polyline...)
	}
	plane := newLocalPlane(polyline[0][0], polyline[0][1])
	pts := make([][2]float64, len(polyline))
	for i, pt := range polyline {
		x, y := plane.toXY(pt[0], pt[1])
		pts[i] = [2]float64{x, y}
	}

	var total float64
	for i := 1; i < len(pts); i++ {
		total += math.Hypot(pts[i][0]-pts[i-1][0], pts[i][1]-pts[i-1][1])
	}
	if total == 0 {
		return append([][2]float64{}, polyline[0])
	}

	// 等弧长采样，并映射回经纬度
	out := make([][2]float64, 0, int(total/spacing)+2)
	out = append(out, polyline[0])
	nextAt := spacing
	var walked float64
	for i := 1; i < len(pts); i++ {
		segLen := math.Hypot(pts[i][0]-pts[i-1][0], pts[i][1]-pts[i-1][1])
		if segLen == 0 {
			continue
		}
		for walked+segLen >= nextAt && nextAt <= total {
			t := (nextAt - walked) / segLen
			out = append(out, [2]float64{
				polyline[i-1][0] + t*(polyline[i][0]-polyline[i-1][0]),
				polyline[i-1][1] + t*(polyline[i][1]-polyline[i-1][1]),
			})
			nextAt += spacing
		}
		walked += segLen
	}
	out = append(out, polyline[len(polyline)-1])
	// 去除首尾/重复采样点（闭合折线首尾同名，避免重复 recall 行）
	dd := out[:1]
	for _, p := range out[1:] {
		if p[0] != dd[len(dd)-1][0] || p[1] != dd[len(dd)-1][1] {
			dd = append(dd, p)
		}
	}
	return dd
}

// ProjectResult 点到折线的投影结果。
type ProjectResult struct {
	// Dist 查询点到折线的最近距离（米）。
	Dist float64
	// T 最近点在折线上的弧长参数（0~1，弧长参数化——review P2#5）。
	T float64
	// SegIndex 最近点所在线段下标。
	SegIndex int
	// Proj 最近点经纬度。
	ProjLng, ProjLat float64
}

// ProjectPointToPolyline 把点投影到折线，返回弧长参数化的最近距离。
func ProjectPointToPolyline(lng, lat float64, polyline [][2]float64) ProjectResult {
	if len(polyline) == 0 {
		return ProjectResult{Dist: math.Inf(1)}
	}
	if len(polyline) == 1 {
		return ProjectResult{
			Dist:    HaversineMeters(lng, lat, polyline[0][0], polyline[0][1]),
			T:       0,
			SegIndex: 0,
			ProjLng:  polyline[0][0],
			ProjLat:  polyline[0][1],
		}
	}
	plane := newLocalPlane(lng, lat)
	px, py := 0.0, 0.0 // 查询点即原点

	bestDist := math.Inf(1)
	bestSeg := 0
	bestSegT := 0.0

	// 各段弧长（平面近似）
	segLen := make([]float64, len(polyline)-1)
	total := 0.0
	pts := make([]([2]float64), len(polyline))
	for i, pt := range polyline {
		x, y := plane.toXY(pt[0], pt[1])
		pts[i] = [2]float64{x, y}
		if i > 0 {
			l := math.Hypot(x-pts[i-1][0], y-pts[i-1][1])
			segLen[i-1] = l
			total += l
		}
	}

	for i := 0; i+1 < len(pts); i++ {
		ax, ay := pts[i][0], pts[i][1]
		bx, by := pts[i+1][0], pts[i+1][1]
		dx, dy := bx-ax, by-ay
		var t float64
		if segLen[i] > 0 {
			t = ((px-ax)*dx + (py-ay)*dy) / (segLen[i] * segLen[i])
		} else {
			t = 0
		}
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
		cx, cy := ax+t*dx, ay+t*dy
		d := math.Hypot(px-cx, py-cy)
		if d < bestDist {
			bestDist = d
			bestSeg = i
			bestSegT = t
		}
	}

	// 汇总弧长参数
	arcBefore := 0.0
	for i := 0; i < bestSeg; i++ {
		arcBefore += segLen[i]
	}
	arc := arcBefore + bestSegT*segLen[bestSeg]
	tGlobal := 0.0
	if total > 0 {
		tGlobal = arc / total
	}

	// 最近点坐标（线段内插）
	a, b := polyline[bestSeg], polyline[bestSeg+1]
	projLng := a[0] + bestSegT*(b[0]-a[0])
	projLat := a[1] + bestSegT*(b[1]-a[1])
	if segLen[bestSeg] == 0 {
		projLng, projLat = a[0], a[1]
	}

	return ProjectResult{
		Dist:    bestDist,
		T:       tGlobal,
		SegIndex: bestSeg,
		ProjLng:  projLng,
		ProjLat:  projLat,
	}
}
