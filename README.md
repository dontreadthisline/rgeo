# rgeo · 反向地理编码

给定一个坐标，rgeo 分别查附近的地名和该点所属的行政区。输入、输出与数据预处理见 [反向地理编码](https://dontreadthisline.github.io/rgeo/)。服务用 Go、Goravel、pgx 和 PostgreSQL，真实数据由 Python 提取 OSM，行政边界另行导入。

## 文晖路的一次反查

[随书实验](https://dontreadthisline.github.io/rgeo/07-diff.html) 从公开地图中选出杭州文晖路的九个实体。在 WGS84 坐标 `(120.15917, 30.2832)` 查询，半径设为 10 米时只查到文晖路，15 米时首项是可的，100 米时首项为全家。两家店到查询点的距离相差 3.26 米。[第四章](https://dontreadthisline.github.io/rgeo/05-rank.html#threshold) 推导了默认规则下的临界距离。

按[第十一章](https://dontreadthisline.github.io/rgeo/07-diff.html#prepare)准备样本，配置应用密钥与专用 PostgreSQL / PostGIS 空库。**`rgeo:migrate` 会删除并重建七张业务表。** 在原始样本库上运行[只读核验程序](docs-book/resources/wenhui/probe.go)，逐米检查 1 至 200 米的反查结果。将 `RGEO_PG_DSN` 设为示例库连接串后执行以下命令。

```bash
./scripts/go.sh run ./docs-book/resources/wenhui
```

[天井实验](https://dontreadthisline.github.io/rgeo/07-diff.html#yard) 可以单独运行。[replay.go](docs-book/resources/yard/replay.go) 使用合成几何模拟 SQL 匹配，不需要数据库。

## HTTP 接口

```http
GET /v1/reverse?lng=120.15917&lat=30.2832&radius=100&num=10
```

| GET 参数 | 约定 |
|:--|:--|
| lng、lat | 必填，经度、纬度，单位为度 |
| coord_type | 默认 wgs84，另可传 gcj02 |
| radius | 默认 100 米，大于 0，至多 2000 米 |
| num | 默认 10 条，范围 1 到 50 |

`GET /healthz` 只表示进程能响应。反查参数错误返回 400，服务初始化或查询失败返回 500。没有周边对象时仍返回 200，首项 `type=admin`。每项 `admin_chain` 都描述查询点。`location` 为 WGS84 代表点，距离按点、折线或面分别计算。

## 查询流程与源码

| 路径 | 可检查的中间结果 |
|:--|:--|
| [HTTP 入口](app/http/controllers/reverse_controller.go) → [编排](internal/rgeo/service.go) | 归一坐标，启动实体与行政两路查询，收齐结果 |
| [覆盖与键](internal/geo) → [查表](internal/storage/queries.go) | S2 层级、半开区间、祖先键，按类型批量读回几何 |
| [召回](internal/recall/recall.go) → [排序](internal/rank/rank.go) | 按类型和编号去重，测距，截到最近 200 项，按分数排序 |
| [行政区](internal/admin/resolver.go) → [空集回退](internal/fallback/fallback.go) | 查点所在叶格的 31 个前缀，逐级判包含，取最细地名 |
| [插值](internal/interp/interp.go) | 可选门牌估计，默认关闭 |

## 导入其他区域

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

文档构建需要 Quarto。打开 [本地讲义](http://127.0.0.1:4888/)。脚本把概述移到 `book.html`，同步更新搜索结果中的入口，再检查每个搜索目标。
