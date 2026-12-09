"""合成冒烟数据（WGS84）：行政三级嵌套 + POI/街道/AOI/门址/插值。

用途：不依赖真实 pbf 走通
  make-smoke-data → rgeo:import → rgeo:admin（--gcj02=false）→ rgeo:selftest → serve → curl
全链路，并验证 P0-1/P0-2/P0-3 修复（AOI 内部点召回 / 祖先链 0..30 / 街道 padding）。
"""

from __future__ import annotations

import json
from collections.abc import Sequence
from pathlib import Path

from rgeo_pipeline.models import Aoi, Coord, Interp, MultiPolygon, Poi, Ring, Street

# 行政层级（嵌套方块，WGS84）
_PROVINCE_RING: Ring = [
    [115.50, 39.50],
    [117.50, 39.50],
    [117.50, 41.00],
    [115.50, 41.00],
    [115.50, 39.50],
]
_CITY_RING: Ring = [
    [116.00, 39.70],
    [117.00, 39.70],
    [117.00, 40.60],
    [116.00, 40.60],
    [116.00, 39.70],
]
_DISTRICT_RING: Ring = [
    [116.20, 39.80],
    [116.80, 39.80],
    [116.80, 40.20],
    [116.20, 40.20],
    [116.20, 39.80],
]


def _feature(adcode: int, name: str, level: str, ring: Ring, parent: int) -> dict[str, object]:
    return {
        "type": "Feature",
        "properties": {"adcode": adcode, "name": name, "level": level, "parent": parent},
        "geometry": {"type": "Polygon", "coordinates": [ring]},
    }


def make_smoke_data(out_dir: Path) -> None:
    """生成 entities/ 与 admin/admin.geojson。"""
    entities = out_dir / "entities"
    admin_dir = out_dir / "admin"
    entities.mkdir(parents=True, exist_ok=True)
    admin_dir.mkdir(parents=True, exist_ok=True)

    # ---- 行政区（三级嵌套；直辖市级市结构走正常 parent 链） ----
    fc = {
        "type": "FeatureCollection",
        "features": [
            _feature(130000, "测试省", "province", _PROVINCE_RING, 100000),
            _feature(130100, "测试市", "city", _CITY_RING, 130000),
            _feature(130101, "测试区", "district", _DISTRICT_RING, 130100),
        ],
    }
    (admin_dir / "admin.geojson").write_text(
        json.dumps(fc, ensure_ascii=False), encoding="utf-8"
    )

    # ---- POI ----
    pois: list[Poi] = [
        Poi(osm_type="n", osm_id=1001, name="测试大厦", cls="office", subclass="company",
            importance=5.0, lng=116.40, lat=39.95),
        Poi(osm_type="n", osm_id=1002, name="测试餐馆", cls="amenity", subclass="restaurant",
            importance=3.0, lng=116.41, lat=39.94),
        Poi(osm_type="n", osm_id=1003, name="测试医院", cls="amenity", subclass="hospital",
            importance=8.0, lng=116.30, lat=40.00),
    ]
    _write_ndjson(entities / "pois.ndjson", pois)

    # ---- 门址点 ----
    addrs: list[Poi] = [
        Poi(osm_type="n", osm_id=2001, name="测试大楼", cls="addr", subclass=None,
            importance=2.0, lng=116.45, lat=39.99,
            address_parts={"housenumber": "12", "street": "测试大街"}),
    ]
    _write_ndjson(entities / "addrs.ndjson", addrs)

    # ---- 街道（穿过测试区） ----
    polyline: list[Coord] = [
        [116.25, 39.90],
        [116.35, 39.95],
        [116.45, 40.00],
        [116.55, 40.05],
        [116.65, 40.10],
    ]
    streets: list[Street] = [
        Street(osm_type="w", osm_id=3001, name="测试大街", cls="residential",
               importance=4.0, polyline=polyline),
    ]
    _write_ndjson(entities / "streets.ndjson", streets)

    # ---- AOI（大公园：正中心为覆盖粗 cell 区域，验证 P0-1） ----
    park_ring: Ring = [
        [116.30, 40.05],
        [116.45, 40.05],
        [116.45, 40.15],
        [116.30, 40.15],
        [116.30, 40.05],
    ]
    park: MultiPolygon = [[park_ring]]
    aois: list[Aoi] = [
        Aoi(osm_type="w", osm_id=4001, name="测试公园", cls="park",
            importance=6.0, center=[116.375, 40.10], polygons=park),
    ]
    _write_ndjson(entities / "aois.ndjson", aois)

    # ---- 插值段（测试大街 1-99 号，偶数） ----
    interps: list[Interp] = [
        Interp(osm_id=5001, street="测试大街", start_num=2, end_num=98, parity="e",
               start=[116.35, 39.95], end=[116.45, 40.00]),
    ]
    _write_ndjson(entities / "interps.ndjson", interps)


def _write_ndjson(path: Path, records: Sequence[object]) -> None:
    for r in records:
        writer = getattr(r, "to_json", None)
        assert callable(writer)
        with path.open("a", encoding="utf-8") as f:
            f.write(writer() + "\n")
