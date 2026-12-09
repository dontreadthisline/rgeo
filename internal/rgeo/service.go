// Package rgeo 顶层编排：主流程 ①-⑦（design §8）。
package rgeo

import (
	"context"
	"sync"

	"rgeo/internal/admin"
	"rgeo/internal/coord"
	"rgeo/internal/entity"
	"rgeo/internal/fallback"
	"rgeo/internal/interp"
	"rgeo/internal/rank"
	"rgeo/internal/recall"
	"rgeo/internal/storage"
)

// Config 服务参数。
type Config struct {
	// DefaultRadius 默认查询半径（米）。
	DefaultRadius float64
	// DefaultMaxNum 默认返回条数。
	DefaultMaxNum int
	// MaxRadius 半径上限。
	MaxRadius float64
	// EnableInterp 是否启用门址插值（中国 OSM 覆盖近零，默认关闭）。
	EnableInterp bool
	// RankParams 打分参数。
	RankParams rank.Params
	// Recall 召回参数。
	Recall recall.Config
}

// Service rgeo 服务。
type Service struct {
	cfg     Config
	db      *storage.DB
	recall  *recall.Service
	admin   *admin.Resolver
	rank    rank.Params
	interp  *interp.Service
}

// New 构造。
func New(db *storage.DB, cfg Config) *Service {
	return &Service{
		cfg:    cfg,
		db:     db,
		recall: recall.New(db, cfg.Recall),
		admin:  admin.New(db),
		rank:   cfg.RankParams,
		interp: interp.New(db),
	}
}

// ReverseRequest 反查请求。
type ReverseRequest struct {
	Lng       float64
	Lat       float64
	CoordType string // "wgs84" | "gcj02"
	Radius    float64
	MaxNum    int
}

// CandidateOut 输出候选。
type CandidateOut struct {
	Type       string             `json:"type"`
	EntityID   int64              `json:"entity_id"`
	Name       string             `json:"name"`
	Class      string             `json:"class"`
	Location   entity.LatLng      `json:"location"`
	Distance   float64            `json:"distance_m"`
	InContour  bool               `json:"in_contour"`
	Score      float64            `json:"score"`
	Address    map[string]string  `json:"address,omitempty"`
	AdminChain entity.AdminChain  `json:"admin_chain"`
}

// Result 反查结果。
type Result struct {
	Input       entity.LatLng   `json:"input"`
	CoordType   string          `json:"coord_type"`
	Confidence  int             `json:"confidence"`
	Top         []CandidateOut  `json:"top"`
	AdminChain  entity.AdminChain `json:"admin_chain"`
}

// Reverse 执行反查主流程。
func (s *Service) Reverse(ctx context.Context, req ReverseRequest) (*Result, error) {
	// ① 坐标统一（GCJ02 → WGS84）
	wgsLng, wgsLat := coord.ToWGS84(req.Lng, req.Lat, req.CoordType)
	q := entity.LatLng{Lng: wgsLng, Lat: wgsLat}

	radius := req.Radius
	if radius <= 0 {
		radius = s.cfg.DefaultRadius
	}
	if radius > s.cfg.MaxRadius {
		radius = s.cfg.MaxRadius
	}
	maxNum := req.MaxNum
	if maxNum <= 0 {
		maxNum = s.cfg.DefaultMaxNum
	}

	// ②④ 召回与行政链并行
	var (
		cands       []entity.Candidate
		adminChain  entity.AdminChain
		recallErr   error
		adminErr    error
		wg          sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		cands, recallErr = s.recall.Recall(ctx, q, radius)
	}()
	go func() {
		defer wg.Done()
		adminChain, adminErr = s.admin.Resolve(ctx, q.Lng, q.Lat)
	}()
	wg.Wait()
	if recallErr != nil {
		return nil, recallErr
	}
	if adminErr != nil {
		return nil, adminErr
	}

	// 门址插值（可选，惰性）：街道候选存在时反解门牌
	if s.cfg.EnableInterp {
		var enriched []entity.Candidate
		enriched = append(enriched, cands...)
		for i := range cands {
			if cands[i].EType != entity.ETypeStreet {
				continue
			}
			vc, err := s.interp.Interpolate(ctx, q, &cands[i])
			if err == nil && vc != nil && vc.Dist <= radius {
				enriched = append(enriched, *vc)
			}
		}
		cands = enriched
	}

	// ⑤⑥ 打分排序 + 回退
	scored := rank.Rank(cands, s.rank, maxNum)
	if len(scored) == 0 {
		np := fallback.NamedPlace(q.Lng, q.Lat, adminChain)
		scored = []entity.ScoredCandidate{{
			Candidate: *np,
			Score:     rank.Score(np, s.rank),
			AdminChain: adminChain,
		}}
	}

	// ⑦ 输出组装
	conf := rank.Confidence(&scored[0])
	out := Result{
		Input:      entity.LatLng{Lng: req.Lng, Lat: req.Lat},
		CoordType:  req.CoordType,
		Confidence: conf,
		Top:        make([]CandidateOut, 0, len(scored)),
		AdminChain: adminChain,
	}
	for _, sc := range scored {
		co := CandidateOut{
			Type:      sc.EType.String(),
			EntityID:  sc.EntityID,
			Name:      sc.Name(),
			Class:     sc.Class(),
			Location:  sc.Location(),
			Distance:  sc.Dist,
			InContour: sc.InContour,
			Score:     sc.Score,
			AdminChain: adminChain,
		}
		if sc.POI != nil && sc.POI.AddressParts != nil {
			co.Address = sc.POI.AddressParts
		}
		if sc.EType == entity.ETypeStreet && sc.Street != nil {
			co.Address = map[string]string{"street": sc.Street.Name}
		}
		out.Top = append(out.Top, co)
	}
	return &out, nil
}

// PreloadAdmin 预热行政区缓存。
func (s *Service) PreloadAdmin(ctx context.Context) error {
	return s.admin.Preload(ctx)
}
