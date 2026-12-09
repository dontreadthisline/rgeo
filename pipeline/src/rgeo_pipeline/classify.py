"""标签分类、AOI 白名单与 importance 计算（design §3.1/§6.2）。

含 review P1 修复：
- P1#2 AOI 白名单 + named-only + 面积上限（弱语义大片面不入库）；
- P1#3 街道要求有 name（无名路对 rgeo 输出无意义）。
"""

from __future__ import annotations

# POI 主类别键（design §3.1）
POI_KEYS: frozenset[str] = frozenset(
    {"amenity", "shop", "office", "tourism", "leisure", "historic", "craft", "healthcare", "aeroway"}
)

# 街道 highway 白名单（可通行路网；排除 footway/path/cycleway 等细粒度）
STREET_HIGHWAYS: frozenset[str] = frozenset(
    {
        "motorway",
        "motorway_link",
        "trunk",
        "trunk_link",
        "primary",
        "primary_link",
        "secondary",
        "secondary_link",
        "tertiary",
        "tertiary_link",
        "residential",
        "unclassified",
        "living_street",
        "service",
        "pedestrian",
        "road",
    }
)

# AOI 白名单： (key, value)。语义面状实体才入库（P1#2）。
AOI_WHITELIST: frozenset[tuple[str, str]] = frozenset(
    {
        ("leisure", "park"),
        ("leisure", "garden"),
        ("leisure", "stadium"),
        ("leisure", "sports_centre"),
        ("leisure", "playground"),
        ("leisure", "water_park"),
        ("leisure", "golf_course"),
        ("leisure", "marina"),
        ("leisure", "zoo"),
        ("amenity", "university"),
        ("amenity", "college"),
        ("amenity", "school"),
        ("amenity", "kindergarten"),
        ("amenity", "hospital"),
        ("amenity", "prison"),
        ("amenity", "place_of_worship"),
        ("amenity", "grave_yard"),
        ("tourism", "zoo"),
        ("tourism", "theme_park"),
        ("tourism", "attraction"),
        ("tourism", "museum"),
        ("landuse", "cemetery"),
        ("aeroway", "aerodrome"),
    }
)

# 面积上限（km²，P1#2：超大面不入库）
AOI_MAX_AREA_KM2: float = 50.0

# importance 基础分（design §6.2：hospital/airport/school > restaurant > bench）
_IMPORTANCE_BASE: dict[str, float] = {
    "hospital": 3.0,
    "university": 3.0,
    "college": 2.5,
    "school": 2.5,
    "aerodrome": 3.0,
    "stadium": 2.0,
    "airport": 3.0,
    "park": 2.0,
    "museum": 2.0,
    "attraction": 2.0,
    "hotel": 1.5,
    "restaurant": 1.5,
    "bank": 1.5,
    "supermarket": 1.5,
    "place_of_worship": 1.5,
}
_IMPORTANCE_DEFAULT: float = 0.5


def is_poi(tags: dict[str, str]) -> bool:
    """是否 POI 实体。"""
    return any(k in POI_KEYS for k in tags)


def is_street(tags: dict[str, str]) -> bool:
    """是否街道实体（P1#3：必须有 name）。"""
    return tags.get("highway") in STREET_HIGHWAYS and bool(tags.get("name"))


def is_addr(tags: dict[str, str]) -> bool:
    """是否门址点。"""
    return "addr:housenumber" in tags


def is_interp(tags: dict[str, str]) -> bool:
    """是否门牌插值段。"""
    return "addr:interpolation" in tags


def aoi_class(tags: dict[str, str]) -> str | None:
    """AOI 白名单类别（key=value），不在白名单返回 None（P1#2）。"""
    for key in ("leisure", "amenity", "tourism", "landuse", "aeroway"):
        value = tags.get(key)
        if value is not None and (key, value) in AOI_WHITELIST:
            return value
    return None


def poi_class(tags: dict[str, str]) -> tuple[str, str | None]:
    """POI 类别：主类别（标签键）+ 细类（值）。"""
    for key in ("amenity", "shop", "office", "tourism", "leisure", "historic", "craft", "healthcare", "aeroway"):
        if key in tags:
            return key, tags[key]
    return "other", None


def importance(tags: dict[str, str], subclass: str | None) -> float:
    """热度分（design §6.2）：基础分(类别) + 2×wikipedia/wikidata + 1×name + 0.5×tag 数。"""
    base = _IMPORTANCE_BASE.get(subclass or "", _IMPORTANCE_DEFAULT)
    score = base
    if "wikipedia" in tags or "wikidata" in tags:
        score += 2.0
    if tags.get("name"):
        score += 1.0
    score += 0.5 * len(tags)
    return round(score, 3)


def interp_parity(value: str) -> str:
    """插值奇偶性归一。"""
    v = value.strip().lower()
    if v in ("even", "e"):
        return "e"
    if v in ("odd", "o"):
        return "o"
    return "a"
