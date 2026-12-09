// Package entity 定义 rgeo 领域的共享实体与召回候选类型。
package entity

import "rgeo/internal/geo"

// EType 实体类型（recall_entity.etype，smallint）。
type EType int16

const (
	// ETypePOI 兴趣点。
	ETypePOI EType = 1
	// ETypeAddr 门址点（addr:housenumber）。
	ETypeAddr EType = 2
	// ETypeAOI 面状兴趣区。
	ETypeAOI EType = 3
	// ETypeStreet 街道。
	ETypeStreet EType = 4
	// ETypeAdmin 行政区兜底（Named Place 虚拟实体）。
	ETypeAdmin EType = 5
)

// String 用于日志与输出。
func (e EType) String() string {
	switch e {
	case ETypePOI:
		return "poi"
	case ETypeAddr:
		return "addr"
	case ETypeAOI:
		return "aoi"
	case ETypeStreet:
		return "street"
	case ETypeAdmin:
		return "admin"
	default:
		return "unknown"
	}
}

// LatLng WGS84 坐标。
type LatLng struct {
	Lng float64 `json:"lng"`
	Lat float64 `json:"lat"`
}

// POI 兴趣点/门址点正排实体。
type POI struct {
	ID           int64             `json:"id"`
	OsmType      string            `json:"osm_type"`
	OsmID        int64             `json:"osm_id"`
	Name         string            `json:"name"`
	Class        string            `json:"class"`
	Subclass     string            `json:"subclass"`
	Importance   float64           `json:"importance"`
	LatLng       LatLng            `json:"location"`
	AddressParts map[string]string `json:"address_parts"`
	Tags         map[string]string `json:"tags"`
}

// AOI 面状实体。
type AOI struct {
	ID         int64             `json:"id"`
	OsmType    string            `json:"osm_type"`
	OsmID      int64             `json:"osm_id"`
	Name       string            `json:"name"`
	Class      string            `json:"class"`
	Importance float64           `json:"importance"`
	Center     LatLng            `json:"center"`
	Polygons   geo.MultiPolygon  `json:"polygons"`
}

// Street 街道实体。
type Street struct {
	ID         int64            `json:"id"`
	OsmType    string           `json:"osm_type"`
	OsmID      int64            `json:"osm_id"`
	Name       string           `json:"name"`
	Class      string           `json:"class"`
	Importance float64          `json:"importance"`
	Polyline   []geo.Pt         `json:"polyline"`
}

// Interp 门牌插值段（可选模块）。
type Interp struct {
	ID       int64   `json:"id"`
	StreetID int64   `json:"street_id"`
	StartNum int     `json:"start_num"`
	EndNum   int     `json:"end_num"`
	Parity   string  `json:"parity"` // e=偶 o=奇 a=全部
	Start    geo.Pt `json:"start"`
	End      geo.Pt `json:"end"`
}

// AdminRec 行政区记录（admin 表）。
type AdminRec struct {
	// ID 即 GB/T 2260 行政区划码（如 110101）。
	ID         int64            `json:"adcode"`
	AdminLevel int              `json:"level"` // 1=省 2=市 3=区县
	Name       string           `json:"name"`
	ParentCode int64            `json:"parent_code"`
}

// AdminChain 行政链，自区县到省（含国家常量）。
type AdminChain []AdminRec

// DeepestName 最深（最细粒度）行政区名。
func (c AdminChain) DeepestName() string {
	for _, a := range c {
		if a.Name != "" {
			return a.Name
		}
	}
	return ""
}

// Named 返回有名字的链。
func (c AdminChain) Named() AdminChain {
	out := make(AdminChain, 0, len(c))
	for _, a := range c {
		if a.Name != "" {
			out = append(out, a)
		}
	}
	return out
}

// Candidate 召回候选（精筛后、排序前）。
type Candidate struct {
	EntityID  int64
	EType     EType
	Dist      float64 // 米；AOI in-contour 时为 0
	InContour bool    // 查询点在 AOI 轮廓内
	T         float64 // 街道投影弧长参数
	POI       *POI
	AOI       *AOI
	Street    *Street
}

// Name 候选名称。
func (c *Candidate) Name() string {
	switch {
	case c.POI != nil:
		return c.POI.Name
	case c.AOI != nil:
		return c.AOI.Name
	case c.Street != nil:
		return c.Street.Name
	default:
		return ""
	}
}

// Importance 候选热度。
func (c *Candidate) Importance() float64 {
	switch {
	case c.POI != nil:
		return c.POI.Importance
	case c.AOI != nil:
		return c.AOI.Importance
	case c.Street != nil:
		return c.Street.Importance
	default:
		return 0
	}
}

// Class 候选类别。
func (c *Candidate) Class() string {
	switch {
	case c.POI != nil:
		return c.POI.Class
	case c.AOI != nil:
		return c.AOI.Class
	case c.Street != nil:
		return c.Street.Class
	default:
		return "administrative"
	}
}

// Location 候选代表坐标。
func (c *Candidate) Location() LatLng {
	switch {
	case c.POI != nil:
		return c.POI.LatLng
	case c.AOI != nil:
		return c.AOI.Center
	case c.Street != nil:
		if len(c.Street.Polyline) > 0 {
			mid := c.Street.Polyline[len(c.Street.Polyline)/2]
			return LatLng{Lng: mid[0], Lat: mid[1]}
		}
	case c.AOI == nil && c.Street == nil && c.POI == nil:
		// Named Place：坐标在 fallback 时填充
	}
	return LatLng{}
}

// Score 排序分（rank 模块填充）。
type ScoredCandidate struct {
	Candidate
	Score      float64 `json:"score"`
	AdminChain AdminChain
}
