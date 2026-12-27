# rgeo · 坐标的归处

给定一个坐标，rgeo 分别查附近的地名和该点所属的行政区。输入、输出与数据预处理见 [反向地理编码八讲](https://dontreadthisline.github.io/rgeo/)。服务用 Go、Goravel、pgx 和 PostgreSQL，真实数据由 Python 提取 OSM，行政边界另行导入。

## 三十秒读一次结果

[随书小地图](https://dontreadthisline.github.io/rgeo/01-intro.html) 画了座带天井的市场。天井中心到书亭 6 米，到最近的内墙 20 米。查询半径设为 15 米，索引命中六行，合并成四个对象，最后只剩书亭。把位置向东挪五米，半径设为 100 米，市场排在书亭前面，人却还在天井里。[评分推导](https://dontreadthisline.github.io/rgeo/05-rank.html) 给出换名的位置。

从仓库根目录复算。只需 Go 1.25 或兼容工具链，不需要数据库。第一条命令跑几何与坐标单测。后两条命令用四个对象逐米检查全部 723 次查询，重建图里的数据并与随书版本比较。

```bash
./scripts/go.sh test ./internal/geo ./internal/coord
lab=docs-book/resources/yard
work=$(mktemp -d)
./scripts/go.sh run "$lab/replay.go" > "$work/trace.js"
cmp "$work/trace.js" "$lab/trace.js"
```

[replay.go](docs-book/resources/yard/replay.go) 在内存模拟 SQL 的前缀条件，调用实际几何与打分函数。它不测 HTTP、连接池或数据库性能。

## 从小地图起一个服务

按[第七讲](https://dontreadthisline.github.io/rgeo/08-api.html)生成 NDJSON、GeoJSON，创建专用 PostgreSQL 库并启用 PostGIS。**`rgeo:migrate` 会删除重建七张业务表。现有数据请保留在另一库。** 行政样本已用 WGS84 表示，导入时传 `--gcj02=false`。样本是虚构的，不要混进正式数据。

```bash
curl -fsS 'http://127.0.0.1:3000/v1/reverse?lng=116&lat=40&radius=100&num=4'
```

期望顺序为书亭、市场、东街 8 号、东街。市场的 `in_contour` 为假，首名的 `confidence` 为 3。更换数据后，同一坐标会返回不同的名字。

| GET 参数 | 约定 |
|:--|:--|
| lng、lat | 必填，经度、纬度，单位为度 |
| coord_type | 默认 wgs84，另可传 gcj02 |
| radius | 默认 100 米，大于 0，至多 2000 米 |
| num | 默认 10 条，范围 1 到 50 |

`GET /healthz` 只表示进程能响应。反查参数错误返回 400，服务初始化或查询失败返回 500。没有周边对象时仍返回 200，首项 `type=admin`。每项 `admin_chain` 都描述查询点。`location` 为 WGS84 代表点，距离按点、折线或面分别计算。

## 从源码追一次查询

| 路径 | 可检查的中间结果 |
|:--|:--|
| [HTTP 入口](app/http/controllers/reverse_controller.go) → [编排](internal/rgeo/service.go) | 归一坐标，启动实体与行政两路查询，收齐结果 |
| [覆盖与键](internal/geo) → [查表](internal/storage/queries.go) | S2 层级、半开区间、祖先键，按类型批量读回几何 |
| [召回](internal/recall/recall.go) → [排序](internal/rank/rank.go) | 按类型和编号去重，测距，截到最近 200 项，按分数排序 |
| [行政区](internal/admin/resolver.go) → [空集回退](internal/fallback/fallback.go) | 查点所在叶格的 31 个前缀，逐级判包含，取最细地名 |
| [插值](internal/interp/interp.go) | 可选门牌估计，默认关闭 |

## 换成真实数据

先取一块小区域。Python 与 uv 版本要求见 [pyproject.toml](pipeline/pyproject.toml)。输出目录用新路径，避免同名中间文件混入上次的行。

```bash
uv run --project pipeline rgeo-pipeline run-extract --pbf region.osm.pbf --out data/region
```

将 `data/region` 交给 `rgeo:import --dir`，再用 `rgeo:admin --file` 导入同一区域的行政边界。DataV 数据默认按 GCJ02 处理。切换为实际区域后先运行 `./scripts/go.sh run . artisan rgeo:selftest` 并记录各类样本数量。[全国构建脚本](scripts/build-dataset.sh) 另需 osmium、预先创建的 `data/osm` 和显式的 PBF 文件参数。它会覆盖中间文件、下载区划并重建数据库。[对照脚本](scripts/diff_amap.py) 会把坐标发往外部服务，限使用可公开的点位。

[数据提取与入库](https://dontreadthisline.github.io/rgeo/06-pipeline.html) · [实验口径](https://dontreadthisline.github.io/rgeo/07-diff.html) · [OpenStreetMap 署名与许可](https://www.openstreetmap.org/copyright)

## 开发与本地阅读

```bash
./scripts/go.sh test ./...
(cd pipeline && uv run pytest -q && uv run mypy src/)
./scripts/build-docs.sh
python3 -m http.server 4888 --bind 127.0.0.1 --directory docs-book/book
```

文档构建需要 Quarto。打开 [本地讲义](http://127.0.0.1:4888/)。脚本把序言移到 `book.html`，同步更新搜索结果中的入口，再检查每个搜索目标。
