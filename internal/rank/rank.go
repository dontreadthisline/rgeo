// Package rank 规则打分（替代 XGBoost 的冷启动方案，design §6）。
//
// score = W(class) × exp(−d/τ(class)) × H(importance) × B(aoi)
package rank

import (
	"math"
	"sort"

	"rgeo/internal/entity"
)

// Params 打分参数表（design §6.1）。
type Params struct {
	// W 类别基准权重（回退链位置先验）。
	W map[entity.EType]float64
	// Tau 距离衰减尺度（米）。
	Tau map[entity.EType]float64
	// HCoef 热度乘子系数：H = 1 + HCoef·ln(1+importance)。
	HCoef float64
	// BInContour 查询点在 AOI 轮廓内的乘子。
	BInContour float64
}

// DefaultParams design §6.1 数值。
func DefaultParams() Params {
	return Params{
		W: map[entity.EType]float64{
			entity.ETypeAddr:   1.00,
			entity.ETypePOI:    0.85,
			entity.ETypeAOI:    0.80,
			entity.ETypeStreet: 0.60,
			entity.ETypeAdmin:  0.30,
		},
		Tau: map[entity.EType]float64{
			entity.ETypeAddr:   60,
			entity.ETypePOI:    60,
			entity.ETypeAOI:    150,
			entity.ETypeStreet: 100,
			entity.ETypeAdmin:  1000,
		},
		HCoef:      0.3,
		BInContour: 2.5,
	}
}

// Score 计算单个候选得分。
func Score(c *entity.Candidate, p Params) float64 {
	w, ok := p.W[c.EType]
	if !ok {
		w = 0.5
	}
	tau, ok := p.Tau[c.EType]
	if !ok || tau <= 0 {
		tau = 100
	}
	d := c.Dist
	b := 1.0
	if c.InContour {
		d = 0
		b = p.BInContour
	}
	h := 1 + p.HCoef*math.Log1p(c.Importance())
	return w * math.Exp(-d/tau) * h * b
}

// Rank 打分并按分值降序排序，截断到 maxNum。
func Rank(cands []entity.Candidate, p Params, maxNum int) []entity.ScoredCandidate {
	out := make([]entity.ScoredCandidate, 0, len(cands))
	for _, c := range cands {
		out = append(out, entity.ScoredCandidate{Candidate: c, Score: Score(&c, p)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if maxNum > 0 && len(out) > maxNum {
		out = out[:maxNum]
	}
	return out
}

// Confidence 置信度分级（design §6.3）。
func Confidence(top *entity.ScoredCandidate) int {
	if top == nil {
		return 1
	}
	switch {
	case top.EType == entity.ETypeAddr && top.Dist < 30:
		return 4
	case top.EType == entity.ETypePOI || top.EType == entity.ETypeAOI:
		return 3
	case top.EType == entity.ETypeStreet:
		return 2
	default:
		return 1
	}
}
