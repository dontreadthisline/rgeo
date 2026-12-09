// Package fallback 回退链兜底：召回全空时以行政链包装 Named Place 虚拟实体。
package fallback

import (
	"rgeo/internal/entity"
	"rgeo/internal/geo"
)

// NamedPlaceID 虚拟实体 id：ADM: + level 12 cellkey（等效 geohash 的本体系定位键）。
func NamedPlaceID(lng, lat float64) string {
	leaf := geo.LeafKey(lng, lat)
	level := 12
	if len(leaf) < level+1 {
		level = len(leaf) - 1
	}
	return "ADM:" + leaf[:level+1]
}

// NamedPlace 构造行政兜底候选。
func NamedPlace(lng, lat float64, chain entity.AdminChain) *entity.Candidate {
	name := chain.DeepestName()
	if name == "" {
		name = "未知区域"
	}
	return &entity.Candidate{
		EntityID: 0,
		EType:    entity.ETypeAdmin,
		Dist:     0,
		POI: &entity.POI{
			Name:   name,
			Class:  "administrative",
			LatLng: entity.LatLng{Lng: lng, Lat: lat},
		},
	}
}
