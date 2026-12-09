// Package importer 离线导入：ndjson 实体 → COPY 入库；DataV GeoJSON → admin + covering。
// 全量重建模式（drop + create + COPY，rgeo:migrate 先行）。
package importer

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rgeo/internal/entity"
	"rgeo/internal/geo"
)

// batchRows 批量 COPY 阈值：控制全国量级导入的内存占用。
const batchRows = 100_000

// EntitiesConfig 实体导入参数。
type EntitiesConfig struct {
	// StreetSampleSpacing 街道采样间距（米），与召回 padding 配套（P0-3）。
	StreetSampleSpacing float64
	// AOICovering AOI covering 参数（review P0-1：入库 level 范围需被召回祖先查询覆盖）。
	AOICovering geo.CoverOptions
}

// Stats 导入统计。
type Stats struct {
	POIs, Addrs, Streets, AOIs, Interps int
	RecallRows, AdminRows, AdminCells   int
}

// ndjson 记录（与 Python pipeline 的输出 schema 对齐）

type poiRecord struct {
	OsmType      string            `json:"osm_type"`
	OsmID        int64             `json:"osm_id"`
	Name         string            `json:"name"`
	Class        string            `json:"class"`
	Subclass     string            `json:"subclass"`
	Importance   float32           `json:"importance"`
	Lng          float64           `json:"lng"`
	Lat          float64           `json:"lat"`
	AddressParts map[string]string `json:"address_parts"`
	Tags         map[string]string `json:"tags"`
}

type aoiRecord struct {
	OsmType     string           `json:"osm_type"`
	OsmID       int64            `json:"osm_id"`
	Name        string           `json:"name"`
	Class       string           `json:"class"`
	Importance  float32          `json:"importance"`
	Center      geo.Pt           `json:"center"`
	Polygons    geo.MultiPolygon `json:"polygons"`
}

type streetRecord struct {
	OsmType    string   `json:"osm_type"`
	OsmID      int64    `json:"osm_id"`
	Name       string   `json:"name"`
	Class      string   `json:"class"`
	Importance float32  `json:"importance"`
	Polyline   []geo.Pt `json:"polyline"`
}

type interpRecord struct {
	OsmID    int64  `json:"osm_id"`
	Street   string `json:"street"`
	StartNum int    `json:"start_num"`
	EndNum   int    `json:"end_num"`
	Parity   string `json:"parity"`
	Start    geo.Pt `json:"start"`
	End      geo.Pt `json:"end"`
}

// copyBatcher 分批 COPY 写入器：攒满 batchSize 行即 COPY，内存有界。
type copyBatcher struct {
	tx      pgx.Tx
	table   pgx.Identifier
	cols    []string
	rows    [][]any
	written int
}

func newCopyBatcher(tx pgx.Tx, table string, cols []string) *copyBatcher {
	return &copyBatcher{
		tx: tx, table: pgx.Identifier{table}, cols: cols,
		rows: make([][]any, 0, batchRows),
	}
}

func (b *copyBatcher) add(row []any) error {
	b.rows = append(b.rows, row)
	if len(b.rows) >= batchRows {
		return b.flush()
	}
	return nil
}

func (b *copyBatcher) flush() error {
	if len(b.rows) == 0 {
		return nil
	}
	if _, err := b.tx.CopyFrom(context.Background(), b.table, b.cols, pgx.CopyFromRows(b.rows)); err != nil {
		return fmt.Errorf("copy %s: %w", b.table.Sanitize(), err)
	}
	b.written += len(b.rows)
	b.rows = b.rows[:0]
	return nil
}

// ImportEntities 从 ndjson 目录导入全部实体（批量 COPY，内存有界）。
// 文件：pois.ndjson / addrs.ndjson / streets.ndjson / aois.ndjson / interps.ndjson。
// 全国量级（千万级召回行）下内存峰值 ~ batchRows × 行宽。
func ImportEntities(ctx context.Context, pool *pgxpool.Pool, dir string, cfg EntitiesConfig) (*Stats, error) {
	if cfg.StreetSampleSpacing <= 0 {
		cfg.StreetSampleSpacing = 80
	}
	if cfg.AOICovering.MaxLevel == 0 {
		cfg.AOICovering = geo.CoverOptions{MinLevel: 8, MaxLevel: 15, MaxCells: 16}
	}
	st := &Stats{}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	poiB := newCopyBatcher(tx, "poi",
		[]string{"id", "osm_type", "osm_id", "name", "class", "subclass", "importance", "lng", "lat", "address_parts", "tags"})
	streetB := newCopyBatcher(tx, "street",
		[]string{"id", "osm_type", "osm_id", "name", "class", "importance", "polyline"})
	aoiB := newCopyBatcher(tx, "aoi",
		[]string{"id", "osm_type", "osm_id", "name", "class", "importance", "center_lng", "center_lat", "geometry"})
	interpB := newCopyBatcher(tx, "addr_interp",
		[]string{"id", "street_id", "start_num", "end_num", "parity", "start_lng", "start_lat", "end_lng", "end_lat"})
	recallB := newCopyBatcher(tx, "recall_entity",
		[]string{"cellkey", "entity_id", "etype"})

	// 去重（跨分片合并时同一实体可能出现多次）
	recallSeen := make(map[string]struct{})
	addRecall := func(cellkey string, id int64, etype int16) error {
		k := cellkey + "|" + strconv.FormatInt(id, 10) + "|" + strconv.Itoa(int(etype))
		if _, ok := recallSeen[k]; ok {
			return nil
		}
		recallSeen[k] = struct{}{}
		st.RecallRows++
		return recallB.add([]any{cellkey, id, etype})
	}

	// 1) POI + 门址（同一张 poi 表，门址 class=addr）
	if err := streamNDJSON(filepath.Join(dir, "pois.ndjson"), func(b []byte) error {
		var r poiRecord
		if err := json.Unmarshal(b, &r); err != nil {
			return fmt.Errorf("poi record: %w", err)
		}
		// 无名 POI 对 rgeo 输出无意义（实测曾占据 top1），跳过
		if r.Name == "" {
			return nil
		}
		st.POIs++
		id := int64(st.POIs + st.Addrs)
		if err := poiB.add(poiToRow(id, r)); err != nil {
			return err
		}
		return addRecall(geo.LeafKey(r.Lng, r.Lat), id, int16(entity.ETypePOI))
	}); err != nil {
		return nil, err
	}
	if err := streamNDJSON(filepath.Join(dir, "addrs.ndjson"), func(b []byte) error {
		var r poiRecord
		if err := json.Unmarshal(b, &r); err != nil {
			return fmt.Errorf("addr record: %w", err)
		}
		if r.Class == "" {
			r.Class = "addr"
		}
		// 无名门址：用 street+housenumber 合成显示名，仍无则跳过
		if r.Name == "" {
			hn := r.AddressParts["housenumber"]
			streetName := r.AddressParts["street"]
			switch {
			case hn != "" && streetName != "":
				r.Name = streetName + " " + hn + "号"
			case hn != "":
				r.Name = hn + "号"
			default:
				return nil
			}
		}
		st.Addrs++
		id := int64(st.POIs + st.Addrs)
		if err := poiB.add(poiToRow(id, r)); err != nil {
			return err
		}
		return addRecall(geo.LeafKey(r.Lng, r.Lat), id, int16(entity.ETypeAddr))
	}); err != nil {
		return nil, err
	}

	// 2) 街道（采样点 leaf；streetIDs 供插值段关联）
	streetIDs := make(map[string]int64)
	if err := streamNDJSON(filepath.Join(dir, "streets.ndjson"), func(b []byte) error {
		var r streetRecord
		if err := json.Unmarshal(b, &r); err != nil {
			return fmt.Errorf("street record: %w", err)
		}
		st.Streets++
		id := int64(st.Streets)
		poly, err := json.Marshal(r.Polyline)
		if err != nil {
			return err
		}
		if err := streetB.add([]any{id, r.OsmType, r.OsmID, r.Name, r.Class, r.Importance, string(poly)}); err != nil {
			return err
		}
		if r.Name != "" && streetIDs[r.Name] == 0 {
			streetIDs[r.Name] = id
		}
		for _, sample := range geo.SamplePolyline(r.Polyline, cfg.StreetSampleSpacing) {
			if err := addRecall(geo.LeafKey(sample[0], sample[1]), id, int16(entity.ETypeStreet)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	// 3) AOI（covering cell 多行，review P0-1 配套）
	if err := streamNDJSON(filepath.Join(dir, "aois.ndjson"), func(b []byte) error {
		var r aoiRecord
		if err := json.Unmarshal(b, &r); err != nil {
			return fmt.Errorf("aoi record: %w", err)
		}
		st.AOIs++
		id := int64(st.AOIs)
		mp, err := json.Marshal(r.Polygons)
		if err != nil {
			return err
		}
		if err := aoiB.add([]any{id, r.OsmType, r.OsmID, r.Name, r.Class, r.Importance,
			r.Center[0], r.Center[1], string(mp)}); err != nil {
			return err
		}
		for _, k := range geo.RectCoveringKeys(r.Polygons, cfg.AOICovering) {
			if err := addRecall(k, id, int16(entity.ETypeAOI)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	// 4) 插值段（可选）
	if err := streamNDJSON(filepath.Join(dir, "interps.ndjson"), func(b []byte) error {
		var r interpRecord
		if err := json.Unmarshal(b, &r); err != nil {
			return fmt.Errorf("interp record: %w", err)
		}
		st.Interps++
		streetID := streetIDs[r.Street]
		return interpB.add([]any{int64(st.Interps), nullableInt64(streetID),
			r.StartNum, r.EndNum, r.Parity, r.Start[0], r.Start[1], r.End[0], r.End[1]})
	}); err != nil {
		return nil, err
	}

	// 全部 flush + 提交
	for _, b := range []*copyBatcher{poiB, streetB, aoiB, interpB, recallB} {
		if err := b.flush(); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return st, nil
}

func poiToRow(id int64, r poiRecord) []any {
	addr, _ := json.Marshal(r.AddressParts)
	tags, _ := json.Marshal(r.Tags)
	return []any{id, r.OsmType, r.OsmID, r.Name, r.Class, r.Subclass, r.Importance, r.Lng, r.Lat,
		jsonOrNull(addr), jsonOrNull(tags)}
}

func jsonOrNull(b []byte) any {
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	return string(b)
}

func nullableInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// streamNDJSON 逐行流式解析 ndjson 文件（文件不存在则跳过）。
func streamNDJSON(path string, fn func([]byte) error) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer func() { _ = f.Close() }()

	r := bufio.NewReaderSize(f, 1<<20)
	lineNo := 0
	for {
		line, err := r.ReadBytes('\n')
		trimmed := trimSpace(line)
		if len(trimmed) > 0 {
			lineNo++
			if err := fn(trimmed); err != nil {
				return fmt.Errorf("%s:%d: %w", path, lineNo, err)
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func trimSpace(b []byte) []byte {
	start, end := 0, len(b)
	for start < end && (b[start] == ' ' || b[start] == '\t' || b[start] == '\r' || b[start] == '\n') {
		start++
	}
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t' || b[end-1] == '\r' || b[end-1] == '\n') {
		end--
	}
	return b[start:end]
}
