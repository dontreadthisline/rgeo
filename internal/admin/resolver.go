// Package admin 行政区划独立模块：covering 查表（祖先 0..30，P0-2 修复）+ 进程内 PIP 精判 + 链组装。
package admin

import (
	"context"
	"sort"
	"sync"

	"rgeo/internal/entity"
	"rgeo/internal/geo"
	"rgeo/internal/storage"
)

// 国家常量（DataV 三级无国家级，链顶固定）。
var countryAdmin = entity.AdminRec{
	ID:         100000,
	AdminLevel: 0,
	Name:       "中国",
	ParentCode: 0,
}

// Resolver 行政区解析器。
type Resolver struct {
	db    *storage.DB
	cache map[int64]storage.AdminFull
	mu    sync.RWMutex
}

// New 构造。行政区数据量小（数千条），简单全量进程内缓存 + 惰性加载。
func New(db *storage.DB) *Resolver {
	return &Resolver{db: db, cache: make(map[int64]storage.AdminFull)}
}

// Resolve 解析坐标的行政链：省/市/区县（含国家常量）。
// 候选来自 admin_cell 祖先查表（level 0..30 全程，覆盖粗 cell），
// 精判用 even-odd PIP；同级多命中取面积最小（design §5.4）；同级零命中向上兜底。
func (r *Resolver) Resolve(ctx context.Context, lng, lat float64) (entity.AdminChain, error) {
	leaf := geo.LeafKey(lng, lat)
	keys := geo.AncestorKeys(leaf) // 31 个：level 0..30（P0-2）
	hits, err := r.db.AdminCellLookup(ctx, keys)
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return entity.AdminChain{}, nil
	}

	ids := make([]int64, 0, len(hits))
	seen := make(map[int64]struct{})
	for _, h := range hits {
		if _, ok := seen[h.AdminID]; ok {
			continue
		}
		seen[h.AdminID] = struct{}{}
		ids = append(ids, h.AdminID)
	}

	admins, err := r.load(ctx, ids)
	if err != nil {
		return nil, err
	}

	// 按级别分组精判：区县(3) → 市(2) → 省(1)
	chain := entity.AdminChain{}
	usedParents := map[int64]struct{}{}
	for _, level := range []int{3, 2, 1} {
		var levelAdmins []storage.AdminFull
		for _, a := range admins {
			if a.Rec.AdminLevel == level {
				levelAdmins = append(levelAdmins, a)
			}
		}
		if len(levelAdmins) == 0 {
			continue // 该级无候选 → 向上兜底（design §5.4）
		}
		var best *storage.AdminFull
		var bestArea float64
		for i := range levelAdmins {
			a := levelAdmins[i]
			if !geo.PointInMulti(lng, lat, a.Rings) {
				continue
			}
			area := geo.PolygonAreaApprox(a.Rings)
			if best == nil || area < bestArea {
				b := a
				best = &b
				bestArea = area
			}
		}
		if best != nil {
			chain = append(chain, best.Rec)
			usedParents[best.Rec.ID] = struct{}{}
		}
	}

	// 组装：区县 → 市 → 省 → 国家，顺序固定
	sort.SliceStable(chain, func(i, j int) bool { return chain[i].AdminLevel > chain[j].AdminLevel })
	if len(chain) > 0 {
		chain = append(chain, countryAdmin)
	}
	return chain, nil
}

// load 批量加载行政区（缓存优先）。
func (r *Resolver) load(ctx context.Context, ids []int64) ([]storage.AdminFull, error) {
	r.mu.RLock()
	missing := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, ok := r.cache[id]; !ok {
			missing = append(missing, id)
		}
	}
	r.mu.RUnlock()

	if len(missing) > 0 {
		loaded, err := r.db.FetchAdmins(ctx, missing)
		if err != nil {
			return nil, err
		}
		r.mu.Lock()
		for _, a := range loaded {
			r.cache[a.Rec.ID] = a
		}
		r.mu.Unlock()
	}

	out := make([]storage.AdminFull, 0, len(ids))
	r.mu.RLock()
	for _, id := range ids {
		if a, ok := r.cache[id]; ok {
			out = append(out, a)
		}
	}
	r.mu.RUnlock()
	return out, nil
}

// Preload 全量预加载行政区几何（服务启动时调用，降低首查延迟）。
func (r *Resolver) Preload(ctx context.Context) error {
	ids, err := r.db.AllAdminIDs(ctx)
	if err != nil {
		return err
	}
	_, err = r.load(ctx, ids)
	return err
}
