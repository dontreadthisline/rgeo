package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"rgeo/internal/entity"
	"rgeo/internal/geo"
)

// RecallRow recall_entity 扫描行。
type RecallRow struct {
	CellKey  string
	EntityID int64
	EType    int16
}

// AdminCellRow admin_cell 查表行。
type AdminCellRow struct {
	CellKey string
	AdminID int64
}

// RecallScan 召回主查询：若干前缀区间（后代）+ 若干精确 key（祖先），单条 SQL。
// 区间与 key 均针对 cellkey（COLLATE "C" 的 B-tree 索引）。
func (d *DB) RecallScan(ctx context.Context, ranges [][2]string, keys []string) ([]RecallRow, error) {
	if len(ranges) == 0 && len(keys) == 0 {
		return nil, nil
	}
	var sb strings.Builder
	args := make([]any, 0, len(ranges)*2+len(keys))
	sb.WriteString("SELECT cellkey, entity_id, etype FROM recall_entity WHERE ")
	for i, r := range ranges {
		if i > 0 {
			sb.WriteString(" OR ")
		}
		sb.WriteString(fmt.Sprintf("(cellkey >= $%d AND cellkey < $%d)", len(args)+1, len(args)+2))
		args = append(args, r[0], r[1])
	}
	if len(keys) > 0 {
		if len(ranges) > 0 {
			sb.WriteString(" OR ")
		}
		sb.WriteString(fmt.Sprintf("cellkey = ANY($%d)", len(args)+1))
		args = append(args, keys)
	}
	rows, err := d.pool.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("recall scan: %w", err)
	}
	defer rows.Close()

	out := make([]RecallRow, 0, 64)
	for rows.Next() {
		var r RecallRow
		if err := rows.Scan(&r.CellKey, &r.EntityID, &r.EType); err != nil {
			return nil, fmt.Errorf("recall scan row: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// FetchPOIs 批量取 POI/门址正排详情。
func (d *DB) FetchPOIs(ctx context.Context, ids []int64) ([]entity.POI, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := d.pool.Query(ctx, `
		SELECT id, osm_type, osm_id, name, class, subclass, importance,
		       lng, lat, address_parts::text, tags::text
		FROM poi WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("fetch pois: %w", err)
	}
	defer rows.Close()

	out := make([]entity.POI, 0, len(ids))
	for rows.Next() {
		var p entity.POI
		var addrJSON, tagsJSON string
		if err := rows.Scan(&p.ID, &p.OsmType, &p.OsmID, &p.Name, &p.Class, &p.Subclass,
			&p.Importance, &p.LatLng.Lng, &p.LatLng.Lat, &addrJSON, &tagsJSON); err != nil {
			return nil, fmt.Errorf("fetch poi row: %w", err)
		}
		p.AddressParts = decodeStringMap(addrJSON)
		p.Tags = decodeStringMap(tagsJSON)
		out = append(out, p)
	}
	return out, rows.Err()
}

// FetchAOIs 批量取 AOI 详情（含几何）。
func (d *DB) FetchAOIs(ctx context.Context, ids []int64) ([]entity.AOI, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := d.pool.Query(ctx, `
		SELECT id, osm_type, osm_id, name, class, importance,
		       center_lng, center_lat, geometry::text
		FROM aoi WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("fetch aois: %w", err)
	}
	defer rows.Close()

	out := make([]entity.AOI, 0, len(ids))
	for rows.Next() {
		var a entity.AOI
		var geomJSON string
		if err := rows.Scan(&a.ID, &a.OsmType, &a.OsmID, &a.Name, &a.Class, &a.Importance,
			&a.Center.Lng, &a.Center.Lat, &geomJSON); err != nil {
			return nil, fmt.Errorf("fetch aoi row: %w", err)
		}
		mp, err := decodeMultiPolygon(geomJSON)
		if err != nil {
			return nil, fmt.Errorf("decode aoi geometry id=%d: %w", a.ID, err)
		}
		a.Polygons = mp
		out = append(out, a)
	}
	return out, rows.Err()
}

// FetchStreets 批量取街道详情（含折线）。
func (d *DB) FetchStreets(ctx context.Context, ids []int64) ([]entity.Street, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := d.pool.Query(ctx, `
		SELECT id, osm_type, osm_id, name, class, importance, polyline::text
		FROM street WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("fetch streets: %w", err)
	}
	defer rows.Close()

	out := make([]entity.Street, 0, len(ids))
	for rows.Next() {
		var s entity.Street
		var lineJSON string
		if err := rows.Scan(&s.ID, &s.OsmType, &s.OsmID, &s.Name, &s.Class, &s.Importance, &lineJSON); err != nil {
			return nil, fmt.Errorf("fetch street row: %w", err)
		}
		pl, err := decodePolyline(lineJSON)
		if err != nil {
			return nil, fmt.Errorf("decode street polyline id=%d: %w", s.ID, err)
		}
		s.Polyline = pl
		out = append(out, s)
	}
	return out, rows.Err()
}

// FetchInterpsByStreetName 按街道名取插值段（可选门址模块，惰性触发）。
func (d *DB) FetchInterpsByStreetName(ctx context.Context, name string) ([]entity.Interp, error) {
	if name == "" {
		return nil, nil
	}
	rows, err := d.pool.Query(ctx, `
		SELECT i.id, COALESCE(i.street_id, 0), i.start_num, i.end_num, i.parity,
		       i.start_lng, i.start_lat, i.end_lng, i.end_lat
		FROM addr_interp i
		JOIN street s ON s.id = i.street_id
		WHERE s.name = $1`, name)
	if err != nil {
		return nil, fmt.Errorf("fetch interps: %w", err)
	}
	defer rows.Close()

	out := make([]entity.Interp, 0, 4)
	for rows.Next() {
		var it entity.Interp
		if err := rows.Scan(&it.ID, &it.StreetID, &it.StartNum, &it.EndNum, &it.Parity,
			&it.Start[0], &it.Start[1], &it.End[0], &it.End[1]); err != nil {
			return nil, fmt.Errorf("fetch interp row: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// AdminCellLookup 行政区查表：输入祖先 key 集合，返回命中行。
func (d *DB) AdminCellLookup(ctx context.Context, keys []string) ([]AdminCellRow, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	rows, err := d.pool.Query(ctx,
		"SELECT cellkey, admin_id FROM admin_cell WHERE cellkey = ANY($1)", keys)
	if err != nil {
		return nil, fmt.Errorf("admin cell lookup: %w", err)
	}
	defer rows.Close()

	out := make([]AdminCellRow, 0, 8)
	for rows.Next() {
		var r AdminCellRow
		if err := rows.Scan(&r.CellKey, &r.AdminID); err != nil {
			return nil, fmt.Errorf("admin cell row: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// FetchAdmins 批量取行政区记录（含 rings 几何）。
func (d *DB) FetchAdmins(ctx context.Context, ids []int64) ([]AdminFull, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := d.pool.Query(ctx, `
		SELECT id, adm_code, admin_level, name, parent_code, rings::text
		FROM admin WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("fetch admins: %w", err)
	}
	defer rows.Close()

	out := make([]AdminFull, 0, len(ids))
	for rows.Next() {
		var a AdminFull
		var ringsJSON string
		if err := rows.Scan(&a.Rec.ID, &a.Rec.ID, &a.Rec.AdminLevel, &a.Rec.Name,
			&a.Rec.ParentCode, &ringsJSON); err != nil {
			return nil, fmt.Errorf("fetch admin row: %w", err)
		}
		mp, err := decodeMultiPolygon(ringsJSON)
		if err != nil {
			return nil, fmt.Errorf("decode admin rings id=%d: %w", a.Rec.ID, err)
		}
		a.Rings = mp
		out = append(out, a)
	}
	return out, rows.Err()
}

// AdminFull 行政区记录 + 几何。
type AdminFull struct {
	Rec   entity.AdminRec
	Rings geo.MultiPolygon
}

// AllAdminIDs 全量行政区 id（preload 用）。
func (d *DB) AllAdminIDs(ctx context.Context) ([]int64, error) {
	rows, err := d.pool.Query(ctx, "SELECT id FROM admin")
	if err != nil {
		return nil, fmt.Errorf("all admin ids: %w", err)
	}
	defer rows.Close()

	ids := make([]int64, 0, 64)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// AllAOIIDs AOI id 随机采样（自检用；limit<=0 表示全量）。
func (d *DB) AllAOIIDs(ctx context.Context, limit int) ([]int64, error) {
	return d.allIDs(ctx, "aoi", limit)
}

// AllStreetIDs 街道 id 随机采样（自检用；limit<=0 表示全量）。
func (d *DB) AllStreetIDs(ctx context.Context, limit int) ([]int64, error) {
	return d.allIDs(ctx, "street", limit)
}

func (d *DB) allIDs(ctx context.Context, table string, limit int) ([]int64, error) {
	q := "SELECT id FROM " + table
	args := []any{}
	if limit > 0 {
		q += " ORDER BY random() LIMIT $1"
		args = append(args, limit)
	}
	rows, err := d.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("all ids %s: %w", table, err)
	}
	defer rows.Close()
	ids := make([]int64, 0, 64)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// CountRecall 统计（健康检查/自检用）。
func (d *DB) CountRecall(ctx context.Context) (int64, error) {
	var n int64
	err := d.pool.QueryRow(ctx, "SELECT count(*) FROM recall_entity").Scan(&n)
	return n, err
}

// CountAdmin 统计。
func (d *DB) CountAdmin(ctx context.Context) (int64, error) {
	var n int64
	err := d.pool.QueryRow(ctx, "SELECT count(*) FROM admin").Scan(&n)
	return n, err
}

// decodeStringMap 解 jsonb 字符串映射。
func decodeStringMap(s string) map[string]string {
	if s == "" || s == "null" {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return nil
	}
	return m
}

// decodeMultiPolygon 解 [[[[lng,lat],...],...],...]。
func decodeMultiPolygon(s string) (geo.MultiPolygon, error) {
	if s == "" || s == "null" {
		return nil, nil
	}
	var mp geo.MultiPolygon
	if err := json.Unmarshal([]byte(s), &mp); err != nil {
		return nil, err
	}
	return mp, nil
}

// decodePolyline 解 [[[lng,lat],...]]。
func decodePolyline(s string) ([]geo.Pt, error) {
	if s == "" || s == "null" {
		return nil, nil
	}
	var pl []geo.Pt
	if err := json.Unmarshal([]byte(s), &pl); err != nil {
		return nil, err
	}
	return pl, nil
}
