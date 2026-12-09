"""OSM pbf → ndjson 实体抽取（pyosmium）。

输出文件（与 Go 导入器目录约定一致）：
  pois.ndjson / addrs.ndjson / streets.ndjson / aois.ndjson / interps.ndjson

约束：
- 单遍流式：pbf 中 nodes → ways → relations 顺序保证关系装配可就地完成；
- 多边形 relation 装配用 shapely polygonize（outer/inner 环）；
- AOI 白名单 / named-only / 面积上限（classify，P1#2）；
- 街道 named-only（classify，P1#3）。
"""

from __future__ import annotations

import json
import math
from dataclasses import dataclass
from pathlib import Path
from typing import IO, Any, Callable, Iterator, cast

import osmium
from shapely.geometry import LineString, Polygon as ShPolygon
from shapely.ops import polygonize, unary_union

from osmium import osm as osmium_osm

from rgeo_pipeline import classify
from rgeo_pipeline.models import Aoi, Coord, Interp, MultiPolygon, Poi, Ring, Street

_WRITE_BUF = 1 << 20

# ndjson 写入器：名字 → 文件句柄
Writer = Callable[[str], IO[str]]


@dataclass(slots=True)
class ExtractStats:
    """抽取统计。"""

    pois: int = 0
    addrs: int = 0
    streets: int = 0
    aois: int = 0
    interps: int = 0
    relations: int = 0


def extract(pbf: Path, out_dir: Path) -> ExtractStats:
    """主入口：抽取 pbf 到 out_dir 的 ndjson 文件组。"""
    stats = ExtractStats()
    out_dir.mkdir(parents=True, exist_ok=True)
    files: dict[str, IO[str]] = {}

    def writer(name: str) -> IO[str]:
        if name not in files:
            files[name] = (out_dir / f"{name}.ndjson").open("w", buffering=_WRITE_BUF)
        return files[name]

    # 节点门牌（插值锚点在 way 处理时回查）
    addr_node_nums: dict[int, int] = {}
    way_coords: dict[int, list[Coord]] = {}
    way_tags: dict[int, dict[str, str]] = {}

    try:
        fp = osmium.FileProcessor(str(pbf)).with_locations()
        for obj in fp:
            if isinstance(obj, osmium_osm.Node):
                _handle_node(obj, writer, stats, addr_node_nums)
            elif isinstance(obj, osmium_osm.Way):
                coords: list[Coord] = [[n.lon, n.lat] for n in obj.nodes]
                tags = dict(obj.tags)
                if len(coords) >= 2:
                    way_coords[obj.id] = coords
                    way_tags[obj.id] = tags
                _handle_way(obj, coords, tags, writer, stats, addr_node_nums)
            elif isinstance(obj, osmium_osm.Relation):
                stats.relations += 1
                _handle_relation(obj, way_coords, way_tags, writer, stats)
    finally:
        for f in files.values():
            f.close()
    return stats


def _handle_node(
    node: osmium_osm.Node,
    writer: Writer,
    stats: ExtractStats,
    addr_node_nums: dict[int, int],
) -> None:
    tags = dict(node.tags)
    if not tags:
        return

    h = tags.get("addr:housenumber")
    if h is not None and h.lstrip("-").isdigit():
        addr_node_nums[node.id] = int(h)

    if classify.is_addr(tags):
        writer("addrs").write(
            Poi(
                osm_type="n",
                osm_id=node.id,
                name=tags.get("name"),
                cls="addr",
                subclass=None,
                importance=classify.importance(tags, None),
                lng=node.lon,
                lat=node.lat,
                address_parts=_addr_parts(tags),
                tags=_keep_tags(tags),
            ).to_json() + "\n"
        )
        stats.addrs += 1
        return

    if classify.is_poi(tags):
        cls, subclass = classify.poi_class(tags)
        writer("pois").write(
            Poi(
                osm_type="n",
                osm_id=node.id,
                name=tags.get("name"),
                cls=cls,
                subclass=subclass,
                importance=classify.importance(tags, subclass),
                lng=node.lon,
                lat=node.lat,
                address_parts=_addr_parts(tags),
                tags=_keep_tags(tags),
            ).to_json() + "\n"
        )
        stats.pois += 1


def _handle_way(
    way: osmium_osm.Way,
    coords: list[Coord],
    tags: dict[str, str],
    writer: Writer,
    stats: ExtractStats,
    addr_node_nums: dict[int, int],
) -> None:
    if not tags or len(coords) < 2:
        return

    # 门牌插值段
    if classify.is_interp(tags):
        start_num = addr_node_nums.get(way.nodes[0].ref, 0)
        end_num = addr_node_nums.get(way.nodes[-1].ref, 0)
        if start_num and end_num and start_num != end_num:
            writer("interps").write(
                Interp(
                    osm_id=way.id,
                    street=tags.get("addr:street") or "",
                    start_num=min(start_num, end_num),
                    end_num=max(start_num, end_num),
                    parity=classify.interp_parity(tags.get("addr:interpolation", "a")),
                    start=coords[0],
                    end=coords[-1],
                ).to_json() + "\n"
            )
            stats.interps += 1
        return

    if classify.is_street(tags):
        writer("streets").write(
            Street(
                osm_type="w",
                osm_id=way.id,
                name=tags.get("name"),
                cls=tags["highway"],
                importance=classify.importance(tags, None),
                polyline=coords,
            ).to_json() + "\n"
        )
        stats.streets += 1
        return

    # AOI（closed way）
    closed = way.nodes[0].ref == way.nodes[-1].ref
    aoi_cls = classify.aoi_class(tags)
    if closed and aoi_cls and tags.get("name"):
        mp = _ring_to_multi(coords)
        if mp and _area_km2(mp) <= classify.AOI_MAX_AREA_KM2:
            writer("aois").write(
                Aoi(
                    osm_type="w",
                    osm_id=way.id,
                    name=tags.get("name"),
                    cls=aoi_cls,
                    importance=classify.importance(tags, aoi_cls),
                    center=_center(mp),
                    polygons=mp,
                ).to_json() + "\n"
            )
            stats.aois += 1
        return

    # way POI（有 POI 标签的 way，取顶点均值代表点）
    if classify.is_poi(tags):
        cls, subclass = classify.poi_class(tags)
        center = _centroid(coords)
        writer("pois").write(
            Poi(
                osm_type="w",
                osm_id=way.id,
                name=tags.get("name"),
                cls=cls,
                subclass=subclass,
                importance=classify.importance(tags, subclass),
                lng=center[0],
                lat=center[1],
                address_parts=_addr_parts(tags),
                tags=_keep_tags(tags),
            ).to_json() + "\n"
        )
        stats.pois += 1


def _handle_relation(
    rel: osmium_osm.Relation,
    way_coords: dict[int, list[Coord]],
    way_tags: dict[int, dict[str, str]],
    writer: Writer,
    stats: ExtractStats,
) -> None:
    tags = dict(rel.tags)
    if tags.get("type") != "multipolygon":
        return
    aoi_cls = classify.aoi_class(tags) or _aoi_class_from_members(way_tags)
    name = tags.get("name")
    if not aoi_cls or not name:
        return

    outer_ids: list[int] = []
    inner_ids: list[int] = []
    for m in rel.members:
        if m.type == "w" and m.ref in way_coords:
            if m.role == "inner":
                inner_ids.append(m.ref)
            else:
                outer_ids.append(m.ref)
    if not outer_ids:
        return

    outer_lines = [LineString(way_coords[w]) for w in outer_ids if len(way_coords[w]) >= 2]
    inner_lines = [LineString(way_coords[w]) for w in inner_ids if len(way_coords[w]) >= 2]
    if not outer_lines:
        return

    try:
        outers = list(polygonize(outer_lines))
        inners = list(polygonize(inner_lines)) if inner_lines else []
    except Exception:
        return
    if not outers:
        return

    inner_union = unary_union(inners) if inners else None
    polygons: list[ShPolygon] = []
    for p in outers:
        q = p.difference(inner_union) if inner_union is not None and p.intersects(inner_union) else p
        if q.is_empty:
            continue
        if q.geom_type == "MultiPolygon":
            polygons.extend(cast("Any", q).geoms)
        else:
            polygons.append(cast(ShPolygon, q))

    mp: MultiPolygon = []
    for p in polygons:
        ring: Ring = [[float(x), float(y)] for x, y in p.exterior.coords]
        holes: list[Ring] = [
            [[float(x), float(y)] for x, y in hole.coords] for hole in p.interiors
        ]
        mp.append([ring, *holes])
    if not mp or _area_km2(mp) > classify.AOI_MAX_AREA_KM2:
        return

    writer("aois").write(
        Aoi(
            osm_type="r",
            osm_id=rel.id,
            name=name,
            cls=aoi_cls,
            importance=classify.importance(tags, aoi_cls),
            center=_center(mp),
            polygons=mp,
        ).to_json() + "\n"
    )
    stats.aois += 1


def _aoi_class_from_members(way_tags: dict[int, dict[str, str]]) -> str | None:
    """relation 自身无白名单标签时，从成员 way 借用。"""
    for tags in way_tags.values():
        c = classify.aoi_class(tags)
        if c:
            return c
    return None


def _ring_to_multi(coords: list[Coord]) -> MultiPolygon | None:
    """闭合 way 坐标 → 单环 MultiPolygon。"""
    if len(coords) < 4:
        return None
    ring: Ring = [[float(c[0]), float(c[1])] for c in coords]
    return [[ring]]


def _area_km2(mp: MultiPolygon) -> float:
    """近似面积（km²，经度 cos 加权，与 Go 侧 geo.PolygonAreaApprox 同口径）。"""
    total = 0.0
    for poly in mp:
        ring = poly[0]
        if len(ring) < 3:
            continue
        lat_ref = sum(c[1] for c in ring) / len(ring)
        s = 0.0
        for i in range(len(ring)):
            x1, y1 = ring[i]
            x2, y2 = ring[(i + 1) % len(ring)]
            s += x1 * y2 - x2 * y1
        total += abs(s) * 0.5 * math.cos(math.radians(lat_ref)) * 111.32 * 111.32
    return total


def _center(mp: MultiPolygon) -> Coord:
    """代表中心（首多边形外环顶点均值）。"""
    ring = mp[0][0]
    n = len(ring)
    return [sum(c[0] for c in ring) / n, sum(c[1] for c in ring) / n]


def _centroid(coords: list[Coord]) -> Coord:
    n = len(coords)
    return [sum(c[0] for c in coords) / n, sum(c[1] for c in coords) / n]


def _addr_parts(tags: dict[str, str]) -> dict[str, str]:
    return {k[len("addr:") :]: v for k, v in tags.items() if k.startswith("addr:")}


_KEEP_TAG_KEYS = (
    "name",
    "name:en",
    "cuisine",
    "phone",
    "website",
    "brand",
    "operator",
    "opening_hours",
    "wikipedia",
    "wikidata",
)


def _keep_tags(tags: dict[str, str]) -> dict[str, str]:
    return {k: v for k, v in tags.items() if k in _KEEP_TAG_KEYS}


def iter_ndjson(path: Path) -> Iterator[dict[str, object]]:
    """读回 ndjson（测试/校验用）。"""
    with path.open(encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if line:
                yield json.loads(line)
