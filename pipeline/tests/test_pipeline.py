"""rgeo-pipeline 单元测试（纯函数层，不依赖 pbf/网络）。"""

from __future__ import annotations

import math
from pathlib import Path

from rgeo_pipeline import classify, extract, smoke
from rgeo_pipeline.models import Aoi, Interp, Poi, Street


def test_poi_classification() -> None:
    assert classify.is_poi({"amenity": "restaurant"})
    assert classify.is_poi({"shop": "supermarket"})
    assert not classify.is_poi({"highway": "primary"})
    assert classify.poi_class({"amenity": "hospital"}) == ("amenity", "hospital")


def test_street_requires_name() -> None:
    # P1#3：无名路不入库
    assert classify.is_street({"highway": "residential", "name": "中关村大街"})
    assert not classify.is_street({"highway": "residential"})
    assert not classify.is_street({"highway": "footway", "name": "小径"})


def test_aoi_whitelist() -> None:
    # P1#2：弱语义大片面不入白名单
    assert classify.aoi_class({"leisure": "park"}) == "park"
    assert classify.aoi_class({"amenity": "university"}) == "university"
    assert classify.aoi_class({"landuse": "residential"}) is None
    assert classify.aoi_class({"landuse": "forest"}) is None


def test_importance() -> None:
    base = classify.importance({"amenity": "hospital", "name": "XX医院"}, "hospital")
    low = classify.importance({"amenity": "bench"}, "bench")
    assert base > low
    # wikipedia 加分
    assert (
        classify.importance({"amenity": "hospital", "wikipedia": "x"}, "hospital")
        > classify.importance({"amenity": "hospital"}, "hospital")
    )


def test_interp_parity() -> None:
    assert classify.interp_parity("even") == "e"
    assert classify.interp_parity("odd") == "o"
    assert classify.interp_parity("all") == "a"


def test_ndjson_roundtrip(tmp_path: Path) -> None:
    # 模型序列化 schema 与 Go 导入器对齐
    poi = Poi(osm_type="n", osm_id=1, name="x", cls="amenity", subclass="cafe",
              importance=1.0, lng=116.0, lat=39.0)
    line = poi.to_json()
    assert '"class":"amenity"' in line
    assert '"osm_type":"n"' in line

    street = Street(osm_type="w", osm_id=2, name="路", cls="primary",
                    importance=1.0, polyline=[[116.0, 39.0], [116.1, 39.1]])
    assert '"polyline":[[116.0,39.0],[116.1,39.1]]' in street.to_json()

    aoi = Aoi(osm_type="w", osm_id=3, name="园", cls="park", importance=1.0,
              center=[116.0, 39.0],
              polygons=[[[[116.0, 39.0], [116.1, 39.0], [116.1, 39.1], [116.0, 39.1], [116.0, 39.0]]]])
    assert '"polygons":[[[[116.0,39.0]' in aoi.to_json()

    interp = Interp(osm_id=4, street="路", start_num=2, end_num=98, parity="e",
                    start=[116.0, 39.0], end=[116.1, 39.1])
    assert '"start_num":2' in interp.to_json()


def test_smoke_data_shapes(tmp_path: Path) -> None:
    smoke.make_smoke_data(tmp_path)
    assert (tmp_path / "entities" / "pois.ndjson").exists()
    assert (tmp_path / "admin" / "admin.geojson").exists()

    # 行政三级嵌套：区 ⊂ 市 ⊂ 省（面积递减）
    import json

    fc = json.loads((tmp_path / "admin" / "admin.geojson").read_text(encoding="utf-8"))
    assert len(fc["features"]) == 3
    rings = {f["properties"]["adcode"]: f["geometry"]["coordinates"][0] for f in fc["features"]}

    def bbox(ring: list[list[float]]) -> tuple[float, float, float, float]:
        xs = [p[0] for p in ring]
        ys = [p[1] for p in ring]
        return min(xs), min(ys), max(xs), max(ys)

    px1, py1, px2, py2 = bbox(rings[130000])
    cx1, cy1, cx2, cy2 = bbox(rings[130100])
    dx1, dy1, dx2, dy2 = bbox(rings[130101])
    assert px1 < cx1 < dx1 and px2 > cx2 > dx2
    assert py1 < cy1 < dy1 and py2 > cy2 > dy2

    # AOI 中心在区内
    aois = list(extract.iter_ndjson(tmp_path / "entities" / "aois.ndjson"))
    assert len(aois) == 1
    assert dx1 < float(aois[0]["center"][0]) < dx2  # type: ignore[index]


def test_area_km2_matches_go_impl() -> None:
    # 1°×1° 方块在纬度 39.8 的近似面积（与 Go geo.PolygonAreaApprox 同公式）
    mp = [[[[116.0, 39.8], [117.0, 39.8], [117.0, 40.8], [116.0, 40.8], [116.0, 39.8]]]]
    area = extract._area_km2(mp)  # noqa: SLF001
    expected = 111.32 * 111.32 * math.cos(math.radians(40.3))
    assert abs(area - expected) / expected < 0.05
