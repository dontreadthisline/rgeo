#!/bin/bash
# rgeo 全国数据集构建（沉淀脚本）
#
# 流程：china pbf → tags-filter 预收缩（内存可行性关键）→ 网格分片（12 块）
#       → 逐块 pyosmium 抽取（单进程内存有界）→ 合并去重 → DataV 三级行政
#       → migrate + import + admin + selftest
#
# 用法：bash scripts/build-dataset.sh [china.pbf 路径]
# 前置：本机 PostgreSQL（rgeo 库）；网络可直连 geo.datav.aliyun.com
#       （本机 http_proxy 若指向未启动的本地代理会被脚本内的 python 直连逻辑绕开）
set -euo pipefail
cd "$(dirname "$0")/.."

PBF="${1:-/Users/didi/my_proj/map-explore/osm-data/china-260712.osm.pbf}"
OUT=data

echo "== 1/7 tags-filter 预收缩（保留业务标签对象，内存可行性的关键）"
osmium tags-filter "$PBF" \
  n/amenity n/shop n/office n/tourism n/leisure n/historic n/craft n/healthcare n/aeroway n/addr:housenumber \
  w/amenity w/shop w/office w/tourism w/leisure w/historic w/craft w/healthcare w/aeroway w/landuse \
  w/highway w/addr:interpolation \
  r/type=multipolygon \
  -o $OUT/osm/china_filtered.osm.pbf --overwrite

echo "== 2/7 网格分片 4x3（单块位置缓存在 16GB 内存内）"
mkdir -p $OUT/osm/tiles $OUT/china
python3 - <<'EOF'
import json
lng_edges = [73.0, 88.6, 104.2, 119.8, 135.5]
lat_edges = [15.0, 28.0, 41.0, 54.0]
extracts = [
    {"output": f"t{r}{c}.osm.pbf", "bbox": [lng_edges[c], lat_edges[r], lng_edges[c+1], lat_edges[r+1]]}
    for r in range(3) for c in range(4)
]
json.dump({"directory": "data/osm/tiles", "extracts": extracts}, open("data/osm/tiles.json", "w"))
EOF
osmium extract -c $OUT/osm/tiles.json $OUT/osm/china_filtered.osm.pbf --overwrite

echo "== 3/7 逐块抽取（重块先行）"
for t in t12 t02 t11 t13 t03 t01 t23 t10 t20 t22 t21 t00; do
  echo "--- $t"
  uv run --project pipeline rgeo-pipeline run-extract \
    --pbf $OUT/osm/tiles/$t.osm.pbf --out $OUT/osm/tiles/${t}_out
done

echo "== 4/7 合并去重"
python3 - <<'EOF'
import json
from pathlib import Path
tiles = ["t00","t01","t02","t03","t10","t11","t12","t13","t20","t21","t22","t23"]
TYPE_CODE = {"n": 1, "w": 2, "r": 3, "i": 4}
for t in ["pois", "addrs", "streets", "aois", "interps"]:
    seen = set()
    with Path(f"data/china/{t}.ndjson").open("w", encoding="utf-8") as out:
        for tile in tiles:
            p = Path(f"data/osm/tiles/{tile}_out/{t}.ndjson")
            if not p.exists():
                continue
            for line in p.open(encoding="utf-8"):
                line = line.strip()
                if not line:
                    continue
                if t == "interps":
                    typ, oid = "i", json.loads(line)["osm_id"]
                else:
                    r = json.loads(line)
                    typ, oid = r["osm_type"], r["osm_id"]
                k = TYPE_CODE.get(typ, 9) * 10**12 + oid
                if k in seen:
                    continue
                seen.add(k)
                out.write(line + "\n")
    print(t, "done", len(seen))
EOF

echo "== 5/7 DataV 三级行政（全国→省→市；直连绕过系统代理）"
uv run --project pipeline rgeo-pipeline fetch-admin-data --out $OUT/admin/china --depth 2
python3 - <<'EOF'
import json
from pathlib import Path
src, seen = Path("data/admin/china"), {}
for f in sorted(src.glob("*_full.json")):
    for feat in json.loads(f.read_text(encoding="utf-8")).get("features", []):
        ac = feat.get("properties", {}).get("adcode")
        if isinstance(ac, int) and ac not in seen:
            seen[ac] = feat
with Path("data/admin/china_admin.geojson").open("w", encoding="utf-8") as out:
    out.write('{"type":"FeatureCollection","features":[')
    for i, feat in enumerate(seen.values()):
        out.write(("," if i else "") + json.dumps(feat, ensure_ascii=False, separators=(",", ":")))
    out.write("]}")
print("admin features:", len(seen))
EOF

echo "== 6/7 建库导入"
./scripts/go.sh run . artisan rgeo:migrate
./scripts/go.sh run . artisan rgeo:import --dir $OUT/china
./scripts/go.sh run . artisan rgeo:admin --file $OUT/admin/china_admin.geojson

echo "== 7/7 自检（admin PIP vs PostGIS / AOI 召回 / 街道召回，随机采样）"
./scripts/go.sh run . artisan rgeo:selftest
echo "全国数据集构建完成。"
