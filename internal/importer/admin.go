package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rgeo/internal/coord"
	"rgeo/internal/geo"
)

// AdminConfig 行政区导入参数。
type AdminConfig struct {
	// GCJ02 DataV GeoJSON 是否为火星坐标（默认 true，导入期统一转 WGS84）。
	GCJ02 bool
	// Covering covering 参数（混合 level，在线祖先链 0..30 全程查表，P0-2）。
	Covering geo.CoverOptions
}

// DefaultAdminConfig 默认参数。
func DefaultAdminConfig() AdminConfig {
	return AdminConfig{
		GCJ02:    true,
		Covering: geo.CoverOptions{MinLevel: 0, MaxLevel: 12, MaxCells: 200},
	}
}

// 直辖市省级行政码前两位（北京 11、天津 12、上海 31、重庆 50）：
// 其区县直接挂省，跳过合成的"市辖区"市级。
var municipalityProvinces = map[int64]bool{11: true, 12: true, 31: true, 50: true}

// adminEntry 导入中间结构。
type adminEntry struct {
	feat   geojsonFeature
	level  int
	adcode int64
	mp     geo.MultiPolygon
}

type geojsonFeature struct {
	Properties struct {
		Adcode flexInt64  `json:"adcode"`
		Name   string     `json:"name"`
		Level  string     `json:"level"` // province/city/district
		Parent parentSpec `json:"parent"`
	} `json:"properties"`
	Geometry json.RawMessage `json:"geometry"`
}

// flexInt64 兼容整数与数字字符串（DataV 的九段线特征 adcode 为 "100000_JD" 之类的
// 非数字串，解析为 invalid，导入期跳过）。
type flexInt64 struct {
	v     int64
	valid bool
}

func (f *flexInt64) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			f.v, f.valid = v, true
		}
		return nil
	}
	var v int64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	f.v, f.valid = v, true
	return nil
}

// parentSpec 兼容 DataV parent 字段两种形态：整数与 {"adcode":x} 对象。
type parentSpec struct{ code int64 }

func (p *parentSpec) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		p.code = 0
		return nil
	}
	if b[0] == '{' {
		var o struct {
			Adcode flexInt64 `json:"adcode"`
		}
		if err := json.Unmarshal(b, &o); err != nil {
			return err
		}
		p.code = o.Adcode.v
		return nil
	}
	var f flexInt64
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	p.code = f.v
	return nil
}

type geojsonGeometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

// ImportAdmin 从 DataV GeoJSON（FeatureCollection）导入行政表 + covering。
// 文件可为单个 FeatureCollection（省/市/区县混合），重复 adcode 以后者为准。
func ImportAdmin(ctx context.Context, pool *pgxpool.Pool, path string, cfg AdminConfig) (*Stats, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read admin geojson: %w", err)
	}
	var fc struct {
		Type     string           `json:"type"`
		Features []geojsonFeature `json:"features"`
	}
	if err := json.Unmarshal(raw, &fc); err != nil {
		return nil, fmt.Errorf("parse geojson: %w", err)
	}
	if len(fc.Features) == 0 {
		return nil, fmt.Errorf("no features in %s", path)
	}

	entries := make([]adminEntry, 0, len(fc.Features))
	byAdcode := make(map[int64]adminEntry)

	for _, f := range fc.Features {
		// 跳过合成的市辖区（review P1#5）与非数字 adcode（九段线 "100000_JD" 等）
		if f.Properties.Name == "市辖区" || !f.Properties.Adcode.valid || f.Properties.Adcode.v == 0 {
			continue
		}
		adcode := f.Properties.Adcode.v
		mp, err := parseGeoJSONGeometry(f.Geometry, cfg.GCJ02)
		if err != nil {
			return nil, fmt.Errorf("adcode %d geometry: %w", adcode, err)
		}
		if len(mp) == 0 {
			continue
		}
		level := adminLevelFrom(f.Properties.Level, adcode)
		e := adminEntry{feat: f, level: level, mp: mp, adcode: adcode}
		entries = append(entries, e)
		byAdcode[adcode] = e
	}

	st := &Stats{}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var cellRows [][]any
	for _, e := range entries {
		adcode := e.adcode
		parent := parentCodeFor(e, byAdcode)
		if p := e.feat.Properties.Parent.code; p != 0 {
			parent = p
		}
		rings, err := json.Marshal(e.mp)
		if err != nil {
			return nil, err
		}
		// PostGIS geometry：由 rings 构造 MultiPolygon GeoJSON
		geomJSON, err := json.Marshal(struct {
			Type        string           `json:"type"`
			Coordinates geo.MultiPolygon `json:"coordinates"`
		}{Type: "MultiPolygon", Coordinates: e.mp})
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO admin (id, adm_code, admin_level, name, parent_code, rings, geometry)
			VALUES ($1, $2, $3, $4, $5, $6, ST_Multi(ST_SetSRID(ST_GeomFromGeoJSON($7), 4326)))
			ON CONFLICT (id) DO UPDATE SET adm_code=EXCLUDED.adm_code,
				admin_level=EXCLUDED.admin_level, name=EXCLUDED.name,
				parent_code=EXCLUDED.parent_code, rings=EXCLUDED.rings, geometry=EXCLUDED.geometry`,
			adcode, adcode, e.level, e.feat.Properties.Name, parent, string(rings), string(geomJSON)); err != nil {
			return nil, fmt.Errorf("insert admin %d: %w", adcode, err)
		}
		st.AdminRows++

		// covering（rect 超集，P0-2：MinLevel 0 允许粗 cell，在线查 0..30）
		for _, k := range geo.RectCoveringKeys(e.mp, cfg.Covering) {
			cellRows = append(cellRows, []any{k, adcode})
		}
	}
	if len(cellRows) > 0 {
		if _, err := tx.CopyFrom(ctx,
			pgx.Identifier{"admin_cell"}, []string{"cellkey", "admin_id"}, pgx.CopyFromRows(cellRows)); err != nil {
			return nil, fmt.Errorf("copy admin_cell: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	st.AdminCells = len(cellRows)
	return st, nil
}

// parentCodeFor 推导父级行政码：properties.parent 优先，
// 否则按 GB/T 2260 结构推导；直辖市区县直挂省（跳过市级，P1#5）。
func parentCodeFor(e adminEntry, byAdcode map[int64]adminEntry) int64 {
	ad := e.adcode
	province := ad / 10000 * 10000
	switch e.level {
	case 3: // 区县
		if municipalityProvinces[ad/10000] {
			return province
		}
		city := ad / 100 * 100
		if city == province {
			return province // 省直辖县级（济源/兵团等）
		}
		if _, ok := byAdcode[city]; ok {
			return city
		}
		return province
	case 2:
		return province
	default:
		return 100000
	}
}

// adminLevelFrom DataV level 字符串 / adcode 结构 → 1省 2市 3区县。
func adminLevelFrom(level string, adcode int64) int {
	switch level {
	case "province":
		return 1
	case "city":
		return 2
	case "district":
		return 3
	}
	if adcode%10000 == 0 {
		return 1
	}
	if adcode%100 == 0 {
		return 2
	}
	return 3
}

// parseGeoJSONGeometry 解析 GeoJSON Polygon/MultiPolygon，按需 GCJ02→WGS84。
func parseGeoJSONGeometry(raw json.RawMessage, gcj02 bool) (geo.MultiPolygon, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var g geojsonGeometry
	if err := json.Unmarshal(raw, &g); err != nil {
		return nil, err
	}
	switch g.Type {
	case "Polygon":
		var rings [][][]float64
		if err := json.Unmarshal(g.Coordinates, &rings); err != nil {
			return nil, err
		}
		return convertRings([][][][]float64{rings}, gcj02), nil
	case "MultiPolygon":
		var polys [][][][]float64
		if err := json.Unmarshal(g.Coordinates, &polys); err != nil {
			return nil, err
		}
		return convertRings(polys, gcj02), nil
	default:
		return nil, fmt.Errorf("unsupported geometry type %q", g.Type)
	}
}

func convertRings(polys [][][][]float64, gcj02 bool) geo.MultiPolygon {
	mp := make(geo.MultiPolygon, 0, len(polys))
	for _, rings := range polys {
		p := make(geo.Polygon, 0, len(rings))
		for _, ring := range rings {
			r := make(geo.Ring, 0, len(ring))
			for _, pt := range ring {
				lng, lat := pt[0], pt[1]
				if gcj02 {
					lng, lat = coord.GCJ02ToWGS84(lng, lat)
				}
				r = append(r, geo.Pt{lng, lat})
			}
			p = append(p, r)
		}
		mp = append(mp, p)
	}
	return mp
}
