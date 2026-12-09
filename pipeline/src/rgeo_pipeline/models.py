"""ndjson 记录模型（与 Go 侧 internal/importer 记录 schema 对齐）。"""

from __future__ import annotations

import json
from dataclasses import asdict, dataclass, field

# GeoJSON 式坐标：[lng, lat]
Coord = list[float]
Ring = list[Coord]
Polygon = list[Ring]
MultiPolygon = list[Polygon]
Polyline = list[Coord]


@dataclass(slots=True)
class Poi:
    """POI / 门址点记录（pois.ndjson / addrs.ndjson）。"""

    osm_type: str
    osm_id: int
    name: str | None
    cls: str
    subclass: str | None
    importance: float
    lng: float
    lat: float
    address_parts: dict[str, str] = field(default_factory=dict)
    tags: dict[str, str] = field(default_factory=dict)

    def to_json(self) -> str:
        d = asdict(self)
        d["class"] = d.pop("cls")
        return json.dumps(d, ensure_ascii=False, separators=(",", ":"))


@dataclass(slots=True)
class Street:
    """街道记录（streets.ndjson）。"""

    osm_type: str
    osm_id: int
    name: str | None
    cls: str
    importance: float
    polyline: Polyline

    def to_json(self) -> str:
        d = asdict(self)
        d["class"] = d.pop("cls")
        return json.dumps(d, ensure_ascii=False, separators=(",", ":"))


@dataclass(slots=True)
class Aoi:
    """AOI 记录（aois.ndjson）。"""

    osm_type: str
    osm_id: int
    name: str | None
    cls: str
    importance: float
    center: Coord
    polygons: MultiPolygon

    def to_json(self) -> str:
        d = asdict(self)
        d["class"] = d.pop("cls")
        return json.dumps(d, ensure_ascii=False, separators=(",", ":"))


@dataclass(slots=True)
class Interp:
    """门牌插值段记录（interps.ndjson）。"""

    osm_id: int
    street: str
    start_num: int
    end_num: int
    parity: str  # e=偶 o=奇 a=全部
    start: Coord
    end: Coord

    def to_json(self) -> str:
        return json.dumps(asdict(self), ensure_ascii=False, separators=(",", ":"))
