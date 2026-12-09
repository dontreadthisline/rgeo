// Package recall 三路召回：点（POI/门址）、面（AOI）、线（街道）。
//
// 核心查询策略（含 review P0 修复）：
//   - P0-3: cover 半径加街道采样间距 padding，保证 d(q,street)<=r 的街道必有采样点入罩；
//   - P0-1: 每个 cover 前缀除区间扫描（后代，命中点实体/采样点）外，
//     同时对其全部祖先做精确匹配（命中粗粒度 AOI covering cell）——双向解析，召回完备；
//   - P0-4: 区间上界用 geo.NextKey 四进制进位。
package recall

import (
	"context"
	"fmt"
	"sort"

	"rgeo/internal/entity"
	"rgeo/internal/geo"
	"rgeo/internal/storage"
)

// Config 召回参数。
type Config struct {
	// StreetSampleSpacing 街道采样间距（米），与导入期一致；cover padding 由此推导。
	StreetSampleSpacing float64
	// CoverMaxCells RegionCoverer MaxCells。
	CoverMaxCells int
	// MaxCandidates 精筛后候选上限（防止 AOI 密集区爆量）。
	MaxCandidates int
	// AOIMinStoredLevel AOI covering 入库的最粗 level（祖先查询可截断到此）。
	AOIMinStoredLevel int
}

// Service 召回服务。
type Service struct {
	db  *storage.DB
	cfg Config
}

// New 构造。
func New(db *storage.DB, cfg Config) *Service {
	if cfg.CoverMaxCells <= 0 {
		cfg.CoverMaxCells = 8
	}
	if cfg.MaxCandidates <= 0 {
		cfg.MaxCandidates = 200
	}
	if cfg.StreetSampleSpacing <= 0 {
		cfg.StreetSampleSpacing = 80
	}
	return &Service{db: db, cfg: cfg}
}

// Recall 执行三路召回 + 精筛。
func (s *Service) Recall(ctx context.Context, q entity.LatLng, radius float64) ([]entity.Candidate, error) {
	// P0-3: padding 覆盖街道采样点
	padRadius := radius + s.cfg.StreetSampleSpacing
	level := geo.RadiusToLevel(padRadius)
	prefixes := geo.CoverPrefixes(q.Lng, q.Lat, padRadius, geo.CoverOptions{
		MinLevel: max(0, level-2),
		MaxLevel: level,
		MaxCells: s.cfg.CoverMaxCells,
	})

	// P0-1: 双向解析
	ranges := make([][2]string, 0, len(prefixes))
	keySet := make(map[string]struct{})
	for _, p := range prefixes {
		ranges = append(ranges, [2]string{p, geo.NextKey(p)})
		for _, anc := range geo.AncestorKeys(p) {
			// 截断：AOI covering 最粗 level 以下不会命中（admin 走独立链路）
			if geo.LevelOf(anc) >= s.cfg.AOIMinStoredLevel {
				keySet[anc] = struct{}{}
			}
		}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}

	rows, err := s.db.RecallScan(ctx, ranges, keys)
	if err != nil {
		return nil, fmt.Errorf("recall: %w", err)
	}

	// 去重（entity_id+etype 复用同一正排表时以扫描侧 etype 为准）
	type key struct {
		id int64
		et int16
	}
	seen := make(map[key]struct{}, len(rows))
	etypeOf := make(map[int64]entity.EType, len(rows))
	poiIDs, aoiIDs, streetIDs := make([]int64, 0, 16), make([]int64, 0, 16), make([]int64, 0, 8)
	for _, r := range rows {
		k := key{r.EntityID, r.EType}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		switch entity.EType(r.EType) {
		case entity.ETypePOI, entity.ETypeAddr:
			poiIDs = append(poiIDs, r.EntityID)
			etypeOf[r.EntityID] = entity.EType(r.EType)
		case entity.ETypeAOI:
			aoiIDs = append(aoiIDs, r.EntityID)
		case entity.ETypeStreet:
			streetIDs = append(streetIDs, r.EntityID)
		}
	}

	cands := make([]entity.Candidate, 0, len(seen))

	// 点：Haversine 精筛
	if len(poiIDs) > 0 {
		pois, err := s.db.FetchPOIs(ctx, poiIDs)
		if err != nil {
			return nil, err
		}
		for i := range pois {
			p := pois[i]
			d := geo.HaversineMeters(q.Lng, q.Lat, p.LatLng.Lng, p.LatLng.Lat)
			if d > radius {
				continue
			}
			et := etypeOf[p.ID]
			if et != entity.ETypeAddr {
				et = entity.ETypePOI
			}
			cands = append(cands, entity.Candidate{
				EntityID: p.ID, EType: et, Dist: d, POI: &p,
			})
		}
	}

	// 面：PIP / 边界距
	if len(aoiIDs) > 0 {
		aois, err := s.db.FetchAOIs(ctx, aoiIDs)
		if err != nil {
			return nil, err
		}
		for i := range aois {
			a := aois[i]
			in := geo.PointInMulti(q.Lng, q.Lat, a.Polygons)
			var d float64
			if in {
				d = 0
			} else {
				d = geo.PointPolygonDistanceMeters(q.Lng, q.Lat, a.Polygons)
				if d > radius {
					continue
				}
			}
			cands = append(cands, entity.Candidate{
				EntityID: a.ID, EType: entity.ETypeAOI, Dist: d, InContour: in, AOI: &a,
			})
		}
	}

	// 线：投影精筛
	if len(streetIDs) > 0 {
		streets, err := s.db.FetchStreets(ctx, streetIDs)
		if err != nil {
			return nil, err
		}
		for i := range streets {
			st := streets[i]
			pr := geo.ProjectPointToPolyline(q.Lng, q.Lat, st.Polyline)
			if pr.Dist > radius {
				continue
			}
			cands = append(cands, entity.Candidate{
				EntityID: st.ID, EType: entity.ETypeStreet, Dist: pr.Dist, T: pr.T, Street: &st,
			})
		}
	}

	// 候选上限：按距离截断
	if len(cands) > s.cfg.MaxCandidates {
		sort.Slice(cands, func(i, j int) bool { return cands[i].Dist < cands[j].Dist })
		cands = cands[:s.cfg.MaxCandidates]
	}
	return cands, nil
}
