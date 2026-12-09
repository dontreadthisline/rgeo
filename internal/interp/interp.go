// Package interp 门牌插值（可选模块，中国 OSM 数据默认关闭，design §7）。
//
// 惰性触发：仅当街道进入 top 候选时，才查该街道关联的插值段做反解，
// 合成虚拟门址实体参与统一排序。
package interp

import (
	"context"
	"fmt"
	"math"

	"rgeo/internal/entity"
	"rgeo/internal/geo"
	"rgeo/internal/storage"
)

// Service 门址插值服务。
type Service struct {
	db *storage.DB
}

// New 构造。
func New(db *storage.DB) *Service {
	return &Service{db: db}
}

// Interpolate 对查询点与街道候选估算门牌号。
// t_s 为查询点在插值段上的投影参数；num = start + t_s×(end−start)，按 parity 取整。
// 返回合成门址候选（ETypeAddr，W 按门址满格参与排序）；无关联插值段返回 nil。
func (s *Service) Interpolate(ctx context.Context, q entity.LatLng, c *entity.Candidate) (*entity.Candidate, error) {
	if c == nil || c.Street == nil || c.Street.Name == "" {
		return nil, nil
	}
	interps, err := s.db.FetchInterpsByStreetName(ctx, c.Street.Name)
	if err != nil {
		return nil, fmt.Errorf("interp: %w", err)
	}
	if len(interps) == 0 {
		return nil, nil
	}

	best := interps[0]
	bestPr := geo.ProjectPointToPolyline(q.Lng, q.Lat, []geo.Pt{best.Start, best.End})
	for i := 1; i < len(interps); i++ {
		pr := geo.ProjectPointToPolyline(q.Lng, q.Lat, []geo.Pt{interps[i].Start, interps[i].End})
		if pr.Dist < bestPr.Dist {
			best = interps[i]
			bestPr = pr
		}
	}

	num := roundByParity(
		float64(best.StartNum)+bestPr.T*float64(best.EndNum-best.StartNum),
		best.Parity,
	)

	vc := entity.Candidate{
		EntityID: -best.ID, // 虚拟实体：负 id 与真实门址点区分
		EType:    entity.ETypeAddr,
		Dist:     bestPr.Dist,
		POI: &entity.POI{
			OsmType:    "i",
			OsmID:      best.ID,
			Name:       c.Street.Name,
			Class:      "addr",
			Importance: 0,
			LatLng:     entity.LatLng{Lng: bestPr.ProjLng, Lat: bestPr.ProjLat},
			AddressParts: map[string]string{
				"housenumber": fmt.Sprintf("%d", num),
				"street":      c.Street.Name,
			},
		},
	}
	return &vc, nil
}

// roundByParity 按 parity 取整：e=偶 o=奇 a=普通取整。
func roundByParity(v float64, parity string) int {
	n := int(math.Round(v))
	switch parity {
	case "e":
		if n%2 != 0 {
			if v > float64(n-1) {
				n++
			} else {
				n--
			}
		}
	case "o":
		if n%2 == 0 {
			if v > float64(n-1) {
				n++
			} else {
				n--
			}
		}
	}
	return n
}
