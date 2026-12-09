# rgeo — OSM + PostgreSQL + S2 反地理编码（reverse geocoding）原型

> 设计文档：`../docs/rgeo-prototype-design.md`（含评审 `../docs/rgeo-prototype-design-review.md` 的 P0 修复已内置于实现）。
> 设计之书（本仓库 `docs-book/`，quarto 构建：`just docs`，预览：`just serve-docs`）：
> 缘起 -> 核心机制（cellkey / 召回 / 行政区 / 排序兜底）-> 数据管线 -> 与高德的对比 -> 接口参考。

## 架构

```
(lng,lat,coord_type) ─► HTTP api ─► coord(GCJ02→WGS84) ─┬─► recall ─► rank ─► fallback ─► JSON
                                                         └─► admin（独立体系）
                                    │
              PostgreSQL（pgx 直连，B-tree cellkey 前缀扫描为热路径）
              ├─ POI 体系：recall_entity / poi / aoi / street / addr_interp —— 纯 B-tree
              └─ admin 体系：admin(rings jsonb + PostGIS geometry) / admin_cell —— 两套检索机制

离线：Python pipeline（uv + typer）── pbf → ndjson ──► Go 导入命令（covering/S2/COPY）
```

要点（相对设计文档的实现决策）：
- **Goravel** 提供 HTTP 路由 / config / artisan 式命令（`app/`、`bootstrap/`、`config/`、`routes/`）；
  热路径 SQL 用 **pgx 直连**（B-tree 前缀区间 + `= ANY` 批查），不走 ORM——召回查询形态（区间 OR + 数组）
  与 ORM 抽象不匹配，这是有意为之。
- **领域逻辑全部在 `internal/`**（geo/coord/recall/admin/rank/fallback/interp/storage/importer），
  框架层只做薄适配——Go 最佳实践：业务不绑框架。
- review P0 修复已落地：P0-1 双向 level 解析（区间扫 + 祖先精确匹配）、P0-2 admin 祖先链 0..30、
  P0-3 街道采样 padding、P0-4 `COLLATE "C"` + `NextKey` 四进制进位。均被 `rgeo:selftest` 实测覆盖。

## 环境（重要：Go 工具链隔离）

本机 go 1.24，依赖（goravel v1.18 / golang/geo）要求 go ≥ 1.25。**不要直接用 `go` 命令**，统一用：

```bash
./scripts/go.sh build ./...        # 等价 go build（GOTOOLCHAIN=auto + 项目级 .go.env）
./scripts/go.sh test ./...
./scripts/go.sh run .
```

原理：`GOTOOLCHAIN=auto` 自动把所需工具链下载到 `~/go/pkg/mod`（增量、无侵入）；
`GOENV=.go.env` 覆盖全局 GOSUMDB（toolchain 校验强制走 sumdb，全局 off 会失败）。
不改动全局 go env、不破坏已导出的变量。

## 快速开始（冒烟链路）

```bash
# 0) 前置：本机 PostgreSQL（已装 postgis 扩展可用）+ createdb rgeo
createdb rgeo

# 1) Python pipeline（uv 管理依赖）
cd pipeline && uv sync && cd ..
uv run --project pipeline rgeo-pipeline make-smoke-data --out data/smoke

# 2) 建表 + 导入
./scripts/go.sh run . artisan rgeo:migrate
./scripts/go.sh run . artisan rgeo:import --dir data/smoke/entities
./scripts/go.sh run . artisan rgeo:admin --file data/smoke/admin/admin.geojson --gcj02=false

# 3) 自检（三个不变式：admin PIP vs PostGIS / AOI 内部点召回 / 街道 30m 召回）
./scripts/go.sh run . artisan rgeo:selftest

# 4) 起服务
./scripts/go.sh run .              # 默认 127.0.0.1:3000
curl "http://127.0.0.1:3000/v1/reverse?lng=116.375&lat=40.10"
curl "http://127.0.0.1:3000/v1/reverse?lng=116.45&lat=40.00&coord_type=gcj02"
```

## API

`GET /v1/reverse`

| 参数 | 说明 |
|---|---|
| `lng`, `lat` | 必填，坐标 |
| `coord_type` | `wgs84`（默认）/ `gcj02`——GCJ02 在入口反偏转为 WGS84 |
| `radius` | 查询半径（米），默认 100，上限 2000 |
| `num` | 返回条数，默认 10 |

输出：`top[]`（type/name/class/location/distance_m/in_contour/score/address/admin_chain）+ `admin_chain` + `confidence`（4 门址 / 3 POI·AOI / 2 街道 / 1 行政兜底）。

## 真实数据接入

```bash
# 全国数据集一键构建（推荐；tags-filter 预收缩 + 网格分片解决 16GB 内存约束）
bash scripts/build-dataset.sh /path/to/china.osm.pbf

# 或分步（省级/市级小数据可直接单文件抽取）
uv run --project pipeline rgeo-pipeline run-extract --pbf data/osm/beijing.pbf --out data/beijing
./scripts/go.sh run . artisan rgeo:import --dir data/beijing

# DataV 行政区划（全国三级递归；脚本内置直连绕过系统代理）
uv run --project pipeline rgeo-pipeline fetch-admin-data --out data/admin/china --depth 2
./scripts/go.sh run . artisan rgeo:admin --file data/admin/china_admin.geojson   # GCJ02 默认开启
```

注意：
- DataV GeoJSON 为 **GCJ02**，`rgeo:admin` 默认 `--gcj02=true` 导入期统一转 WGS84；
- 中国 OSM 的 `addr:housenumber` 覆盖近零，门址级精度默认不可达（`enable_interp` 亦默认关闭）；
- 建议先按省/市 extract（`osmium extract` 子集），原型量级按省级部署。

## 命令一览

| 命令 | 说明 |
|---|---|
| `rgeo:migrate` | 全量重建 schema（drop + create） |
| `rgeo:import --dir <ndjson目录>` | 实体导入（COPY；街道采样 80m；AOI covering L8-15） |
| `rgeo:admin --file <geojson> [--gcj02]` | 行政区导入（covering L0-12，rings + PostGIS geometry） |
| `rgeo:selftest` | 三个召回/PIP 不变式自检（合入新数据后必跑） |

## 测试

```bash
./scripts/go.sh test ./...           # Go：cellkey/cover/PIP/投影/GCJ02 往返等
cd pipeline && uv run pytest -q && uv run mypy src/   # Python：分类/模型/smoke/类型检查
```

## 目录

```
rgeo/
├── main.go / bootstrap/ / config/ / routes/     # Goravel 骨架（HTTP + artisan 命令）
├── app/                                          # controllers / console commands / services 装配
├── internal/
│   ├── geo/          # S2 cellkey 编码/cover/球面距离/PIP/折线投影（弧长参数化）
│   ├── coord/        # GCJ02 ↔ WGS84
│   ├── storage/      # pgx 池 + 全部 SQL（前缀区间 OR + = ANY 批查）
│   ├── recall/       # 三路召回 + 双向 level 解析（P0-1/P0-3/P0-4）
│   ├── admin/        # 祖先链 0..30 查表 + PIP + 链组装（P0-2）
│   ├── rank/         # 规则打分 W/τ/H/B（design §6）
│   ├── fallback/     # Named Place 兜底
│   ├── interp/       # 门牌插值（可选，默认关闭）
│   ├── importer/     # ndjson → COPY；DataV GeoJSON → admin + covering
│   └── rgeo/         # 主流程编排 ①-⑦
├── pipeline/        # Python（uv + typer + pyosmium/osmium + shapely，mypy strict）
├── docs-book/       # 设计之书（quarto：落地页 + 8 章，just docs 构建）
└── scripts/go.sh    # Go 工具链隔离入口
```

## 已知边界（原型口径）

- 未做 cell 级结果缓存（`reverse-geocoding-architecture.md` §4.4 的 LRU 演进项）；
- AOI/街道正排全量拉取精筛，AOI 密集区候选上限 200（P2#1 的粗筛优化未做）；
- 街道未做同名 way 合并（P1#3 后半），同名多 way 会各占候选位；
- 排序参数（W/τ/H/B）为设计文档拍脑袋值，待评测信号校准。

## diff 工具（沉淀）

`scripts/diff_amap.py`：rgeo vs 高德网页版 regeo（event-frontend 同链路）的对比测试。
默认 18 个北京代表性点（地标/CBD/AOI 内部/主干道/居住区/机场/山区/深山），
区县与道路双维度判定，产出 markdown 报告。仅标准库、显式绕过系统代理、
GCJ02 转换与 Go internal/coord 同公式。详见 `../docs/rgeo-amap-diff-report.md`。

```bash
python3 scripts/diff_amap.py                     # 服务需在跑
python3 scripts/diff_amap.py --points x.json --out r.md
```
