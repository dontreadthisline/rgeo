#!/usr/bin/env python3
"""rgeo vs 高德（amap.com/service/regeo）逆地理编码 diff 测试。

背景：event-frontend 的路线选点走 vite proxy → https://www.amap.com/service/regeo
（高德网页版内部 rgeo 接口，非官方 REST API，无 key，需浏览器 UA/Referer）。
本脚本对同一批代表性 WGS84 坐标分别查询双方，对比行政区链与道路召回。

坐标系约定（重要）：
- rgeo 输入 WGS84（coord_type=wgs84，服务内部不转换）；
- 高德体系为 GCJ02，输入前用与 Go internal/coord 相同的公式做 WGS84→GCJ02；
- 注：event-frontend 把 maplibre（OSM 底图，WGS84）坐标直接透传给高德，
  存在 ~500m 系统性偏移——本脚本按"正确口径"（转 GCJ02）对比，
  该前端问题在报告中另行说明。

用法：
  python3 scripts/diff_amap.py [--base http://127.0.0.1:3000] \
                                [--out data/diff/amap_diff_report.md] \
                                [--points points.json] [--sleep 0.3]

输出：markdown 报告（逐点明细 + 汇总统计）。
仅依赖标准库；显式绕过系统代理（http_proxy 指向本机 ClashX 时直连中国站点会失败）。
"""

from __future__ import annotations

import argparse
import json
import math
import sys
import time
import urllib.request
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

AMAP_URL = "https://www.amap.com/service/regeo"
AMAP_HEADERS = {
    "User-Agent": (
        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) "
        "AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
    ),
    "Referer": "https://www.amap.com/",
}

# 绕过系统代理的 opener（http_proxy 指向 127.0.0.1:7890 但代理未开时直连会失败）
_opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))


# ---------- GCJ02（与 rgeo internal/coord 同公式） ----------

_A = 6378245.0
_EE = 0.00669342162296594323


def _out_of_china(lng: float, lat: float) -> bool:
    return lng < 72.004 or lng > 137.8347 or lat < 0.8293 or lat > 55.8271


def _tlat(x: float, y: float) -> float:
    r = -100.0 + 2.0 * x + 3.0 * y + 0.2 * y * y + 0.1 * x * y + 0.2 * math.sqrt(abs(x))
    r += (20.0 * math.sin(6.0 * x * math.pi) + 20.0 * math.sin(2.0 * x * math.pi)) * 2.0 / 3.0
    r += (20.0 * math.sin(math.pi * y) + 40.0 * math.sin(y / 3.0 * math.pi)) * 2.0 / 3.0
    r += (160.0 * math.sin(y / 12.0 * math.pi) + 320.0 * math.sin(y * math.pi / 30.0)) * 2.0 / 3.0
    return r


def _tlng(x: float, y: float) -> float:
    r = 300.0 + x + 2.0 * y + 0.1 * x * x + 0.1 * x * y + 0.1 * math.sqrt(abs(x))
    r += (20.0 * math.sin(6.0 * x * math.pi) + 20.0 * math.sin(2.0 * x * math.pi)) * 2.0 / 3.0
    r += (20.0 * math.sin(math.pi * x) + 40.0 * math.sin(x / 3.0 * math.pi)) * 2.0 / 3.0
    r += (150.0 * math.sin(x / 12.0 * math.pi) + 300.0 * math.sin(x / 30.0 * math.pi)) * 2.0 / 3.0
    return r


def wgs84_to_gcj02(lng: float, lat: float) -> tuple[float, float]:
    if _out_of_china(lng, lat):
        return lng, lat
    dlat = _tlat(lng - 105.0, lat - 35.0)
    dlng = _tlng(lng - 105.0, lat - 35.0)
    radlat = lat / 180.0 * math.pi
    magic = 1 - _EE * math.sin(radlat) ** 2
    sqrtmagic = math.sqrt(magic)
    dlat = (dlat * 180.0) / ((_A * (1 - _EE)) / (magic * sqrtmagic) * math.pi)
    dlng = (dlng * 180.0) / (_A / sqrtmagic * math.cos(radlat) * math.pi)
    return lng + dlng, lat + dlat


# ---------- 代表性点集（北京，WGS84） ----------

DEFAULT_POINTS: list[dict[str, Any]] = [
    {"name": "天安门", "cat": "地标POI密集", "lng": 116.397, "lat": 39.909},
    {"name": "国贸桥", "cat": "CBD", "lng": 116.461, "lat": 39.909},
    {"name": "中关村大街", "cat": "科教区", "lng": 116.316, "lat": 39.984},
    {"name": "五道口", "cat": "商圈", "lng": 116.338, "lat": 39.992},
    {"name": "奥林匹克森林公园中心", "cat": "大AOI内部", "lng": 116.390, "lat": 40.012},
    {"name": "颐和园", "cat": "公园AOI", "lng": 116.269, "lat": 39.999},
    {"name": "长安街(西单段)", "cat": "主干道", "lng": 116.360, "lat": 39.906},
    {"name": "东二环(东直门)", "cat": "主干道", "lng": 116.430, "lat": 39.930},
    {"name": "望京", "cat": "大型居住区", "lng": 116.471, "lat": 39.996},
    {"name": "回龙观", "cat": "大型居住区", "lng": 116.337, "lat": 40.074},
    {"name": "通州城区", "cat": "远城新城", "lng": 116.656, "lat": 39.909},
    {"name": "亦庄经开区", "cat": "工业区", "lng": 116.501, "lat": 39.795},
    {"name": "首都机场T3", "cat": "机场AOI", "lng": 116.601, "lat": 40.081},
    {"name": "大兴机场", "cat": "机场AOI", "lng": 116.410, "lat": 39.510},
    {"name": "延庆城区", "cat": "山区郊县", "lng": 115.975, "lat": 40.456},
    {"name": "门头沟山区", "cat": "荒野弱覆盖", "lng": 116.050, "lat": 39.950},
    {"name": "顺义马坡", "cat": "郊区平原", "lng": 116.650, "lat": 40.150},
    {"name": "十渡风景区", "cat": "深山景区", "lng": 115.660, "lat": 39.650},
    # ---- 全国城市（v2 扩充） ----
    {"name": "上海人民广场", "cat": "全国-地标", "lng": 121.474, "lat": 31.230},
    {"name": "上海陆家嘴", "cat": "全国-CBD", "lng": 121.501, "lat": 31.239},
    {"name": "广州塔", "cat": "全国-地标", "lng": 113.324, "lat": 23.106},
    {"name": "深圳市民中心", "cat": "全国-CBD", "lng": 114.058, "lat": 22.545},
    {"name": "成都天府广场", "cat": "全国-地标", "lng": 104.066, "lat": 30.657},
    {"name": "杭州西湖断桥", "cat": "全国-景区", "lng": 120.150, "lat": 30.259},
    {"name": "武汉黄鹤楼", "cat": "全国-地标", "lng": 114.301, "lat": 30.548},
    {"name": "西安钟楼", "cat": "全国-地标", "lng": 108.943, "lat": 34.341},
    {"name": "重庆解放碑", "cat": "全国-CBD", "lng": 106.563, "lat": 29.558},
    {"name": "沈阳故宫", "cat": "全国-地标", "lng": 123.452, "lat": 41.796},
    {"name": "昆明翠湖", "cat": "全国-公园", "lng": 102.713, "lat": 25.048},
    {"name": "乌鲁木齐红山公园", "cat": "全国-边疆城市", "lng": 87.592, "lat": 43.811},
]


# ---------- 查询 ----------

@dataclass
class RgeoResult:
    ok: bool
    district: str = ""
    city: str = ""
    province: str = ""
    top_type: str = ""
    top_name: str = ""
    top_dist: float = -1.0
    confidence: int = 0
    top_street: str = ""
    street_names: list[str] = field(default_factory=list)
    error: str = ""


@dataclass
class AmapResult:
    ok: bool
    district: str = ""
    city: str = ""
    province: str = ""
    roads: list[str] = field(default_factory=list)
    road_dists: list[float] = field(default_factory=list)
    error: str = ""


def query_rgeo(base: str, lng: float, lat: float, timeout: float = 5.0) -> RgeoResult:
    url = f"{base}/v1/reverse?lng={lng}&lat={lat}&coord_type=wgs84&num=30&radius=300"
    try:
        with _opener.open(url, timeout=timeout) as r:
            d = json.loads(r.read().decode())
        data = d.get("data", {})
        chain = data.get("admin_chain") or []
        res = RgeoResult(ok=True)
        for a in chain:
            lv, name = a.get("level"), a.get("name", "")
            if lv == 3:
                res.district = name
            elif lv == 2:
                res.city = name
            elif lv == 1:
                res.province = name
        res.confidence = data.get("confidence", 0)
        top = (data.get("top") or [{}])[0]
        res.top_type = top.get("type", "")
        res.top_name = top.get("name", "")
        res.top_dist = top.get("distance_m", -1.0)
        if res.top_type == "street":
            res.top_street = res.top_name
        for c in data.get("top") or []:
            if c.get("type") == "street" and c.get("name"):
                res.street_names.append(c["name"])
        return res
    except Exception as e:  # noqa: BLE001
        return RgeoResult(ok=False, error=str(e))


def query_amap(lng_gcj: float, lat_gcj: float, timeout: float = 8.0) -> AmapResult:
    url = f"{AMAP_URL}?longitude={lng_gcj:.6f}&latitude={lat_gcj:.6f}"
    req = urllib.request.Request(url, headers=AMAP_HEADERS)
    try:
        with _opener.open(req, timeout=timeout) as r:
            d = json.loads(r.read().decode())
        data = d.get("data", {})
        res = AmapResult(
            ok=str(data.get("status", data.get("code", "0"))) in ("1", "true", "Successful."),
            district=data.get("district", ""),
            city=data.get("city", ""),
            province=data.get("province", ""),
        )
        for road in data.get("road_list") or []:
            if road.get("name"):
                res.roads.append(road["name"])
                try:
                    res.road_dists.append(float(road.get("distance", 9999)))
                except (TypeError, ValueError):
                    res.road_dists.append(9999.0)
        return res
    except Exception as e:  # noqa: BLE001
        return AmapResult(ok=False, error=str(e))


# ---------- 对比 ----------

def name_match(a: str, b: str) -> str:
    """名称匹配等级：eq=完全相等 / sub=包含 / miss=不匹配。"""
    a, b = a.strip(), b.strip()
    if not a or not b:
        return "miss"
    if a == b:
        return "eq"
    if a in b or b in a:
        return "sub"
    return "miss"


@dataclass
class Row:
    name: str
    cat: str
    lng: float
    lat: float
    ours: RgeoResult
    amap: AmapResult
    district_verdict: str = ""
    road_verdict: str = ""
    note: str = ""


def diff_row(p: dict[str, Any], base: str) -> Row:
    ours = query_rgeo(base, p["lng"], p["lat"])
    gcj_lng, gcj_lat = wgs84_to_gcj02(p["lng"], p["lat"])
    amap = query_amap(gcj_lng, gcj_lat)

    row = Row(name=p["name"], cat=p.get("cat", ""), lng=p["lng"], lat=p["lat"],
              ours=ours, amap=amap)

    # district 判定
    if not amap.ok:
        row.district_verdict = "amap-err"
    elif not ours.ok:
        row.district_verdict = "rgeo-err"
    elif not amap.district and not ours.district:
        row.district_verdict = "both-empty"
    elif ours.district == amap.district:
        row.district_verdict = "eq"
    elif name_match(ours.district, amap.district) == "sub":
        row.district_verdict = "sub"
    elif not ours.district:
        row.district_verdict = "ours-empty"
    else:
        row.district_verdict = "ne"

    # road 判定：ours 任一街道候选与 amap road_list 交集
    if not amap.ok or not ours.ok:
        row.road_verdict = "err"
    elif not ours.street_names and not amap.roads:
        row.road_verdict = "both-none"
    elif not ours.street_names:
        row.road_verdict = "ours-none"
    elif not amap.roads:
        row.road_verdict = "amap-none"
    else:
        best = "miss"
        for s in ours.street_names:
            for t in amap.roads:
                m = name_match(s, t)
                if m == "eq":
                    best = "eq"
                    break
                if m == "sub":
                    best = "sub"
        row.road_verdict = best
    return row


# ---------- 报告 ----------

def verdict_mark(v: str) -> str:
    return {
        "eq": "✓", "sub": "≈", "ne": "✗", "both-empty": "—",
        "ours-empty": "✗(空)", "amap-err": "?", "rgeo-err": "?",
        "both-none": "—", "ours-none": "✗(无)", "amap-none": "≈(高德无)",
        "err": "?", "miss": "✗",
    }.get(v, v)


def fmt_top(r: RgeoResult) -> str:
    if not r.ok:
        return "ERR: " + r.error[:40]
    if not r.top_name:
        return "(空)"
    d = f"{r.top_dist:.0f}m" if r.top_dist >= 0 else "?"
    return f"{r.top_type}:{r.top_name}({d})"


def fmt_roads(r: AmapResult) -> str:
    if not r.ok:
        return "ERR"
    if not r.roads:
        return "(无)"
    return r.roads[0] + (f" 等{len(r.roads)}条" if len(r.roads) > 1 else "")


def build_report(rows: list[Row], meta: dict[str, Any]) -> str:
    n = len(rows)
    dist_eq = sum(1 for r in rows if r.district_verdict == "eq")
    dist_sub = sum(1 for r in rows if r.district_verdict == "sub")
    dist_ne = sum(1 for r in rows if r.district_verdict in ("ne", "ours-empty", "amap-err", "rgeo-err"))
    prov_eq = sum(1 for r in rows if r.ours.ok and r.amap.ok and r.ours.province == r.amap.province)
    city_eq = sum(1 for r in rows if r.ours.ok and r.amap.ok and r.ours.city == r.amap.city)

    road_both = [r for r in rows if r.ours.ok and r.amap.ok and r.ours.street_names and r.amap.roads]
    road_eq = sum(1 for r in road_both if r.road_verdict == "eq")
    road_sub = sum(1 for r in road_both if r.road_verdict == "sub")
    road_ours_none = sum(1 for r in rows if r.road_verdict == "ours-none")
    road_amap_none = sum(1 for r in rows if r.road_verdict == "amap-none")

    lines: list[str] = []
    lines.append("# rgeo vs 高德 regeo diff 报告\n")
    lines.append(f"- 生成时间：{meta['time']}")
    lines.append(f"- rgeo 端点：{meta['base']}（数据：OSM 北京子集 + DataV 三级行政，详见 rgeo/README）")
    lines.append("- 高德端点：https://www.amap.com/service/regeo（网页版内部接口，event-frontend 同源）")
    lines.append(f"- 样本：{n} 个代表性 WGS84 点（高德侧经 WGS84→GCJ02 转换后查询）\n")

    lines.append("## 汇总\n")
    lines.append(f"| 指标 | 命中 | 占比 |")
    lines.append(f"|---|---|---|")
    lines.append(f"| 区县级一致（eq） | {dist_eq}/{n} | {dist_eq/n:.0%} |")
    if dist_sub:
        lines.append(f"| 区县级近似（sub，命名差异） | {dist_sub}/{n} | {dist_sub/n:.0%} |")
    lines.append(f"| 区县级不一致/异常 | {dist_ne}/{n} | {dist_ne/n:.0%} |")
    lines.append(f"| 省级一致 | {prov_eq}/{n} | {prov_eq/n:.0%} |")
    lines.append(f"| 市级一致（高德含直辖市重复） | {city_eq}/{n} | {city_eq/n:.0%} |")
    if road_both:
        lines.append(
            f"| 道路名完全一致（双方都有路，n={len(road_both)}） | {road_eq}/{len(road_both)} | {road_eq/len(road_both):.0%} |"
        )
        lines.append(
            f"| 道路名包含匹配（sub） | {road_sub}/{len(road_both)} | {road_sub/len(road_both):.0%} |"
        )
    lines.append(f"| rgeo 无路但高德有路 | {road_ours_none}/{n} | {road_ours_none/n:.0%} |")
    lines.append(f"| 高德无路但 rgeo 有路 | {road_amap_none}/{n} | {road_amap_none/n:.0%} |")
    lines.append("")

    lines.append("## 逐点明细\n")
    lines.append("| # | 点 | 场景 | 区县 | 道路 | rgeo top1 | 高德首路 | rgeo 区县 | 高德区县 |")
    lines.append("|---|---|---|---|---|---|---|---|---|")
    for i, r in enumerate(rows, 1):
        lines.append(
            f"| {i} | {r.name} | {r.cat} "
            f"| {verdict_mark(r.district_verdict)} | {verdict_mark(r.road_verdict)} "
            f"| {fmt_top(r.ours)} | {fmt_roads(r.amap)} "
            f"| {r.ours.district or '(空)'} | {r.amap.district or '(空)'} |"
        )
    lines.append("")

    # 差异分析
    ne_rows = [r for r in rows if r.district_verdict in ("ne", "ours-empty", "amap-err", "rgeo-err")]
    lines.append("## 区县差异点分析\n")
    if not ne_rows:
        lines.append("无区县级差异。")
    else:
        for r in ne_rows:
            lines.append(f"### {r.name}（{r.cat}）({r.lng}, {r.lat})\n")
            lines.append(f"- rgeo：district={r.ours.district or '(空)'}，province={r.ours.province or '(空)'}")
            lines.append(f"- 高德：district={r.amap.district or '(空)'}，province={r.amap.province or '(空)'}")
            if r.ours.error or r.amap.error:
                lines.append(f"- 错误：rgeo={r.ours.error or '-'}；amap={r.amap.error or '-'}")
            lines.append("")

    road_diff = [r for r in rows if r.road_verdict in ("miss", "ours-none", "amap-none")]
    lines.append("## 道路差异点分析\n")
    if not road_diff:
        lines.append("无道路级差异（或双方均无路）。")
    else:
        for r in road_diff:
            lines.append(f"### {r.name}（{r.cat}）\n")
            lines.append(f"- rgeo 街道候选：{'、'.join(r.ours.street_names) or '(无)'}")
            lines.append(f"- 高德道路：{'、'.join(r.amap.roads[:3]) or '(无)'}")
            lines.append("")

    lines.append("## 说明与已知口径差异\n")
    lines.append("1. 数据源不同：rgeo 用 OSM（路名/POI 覆盖远弱于图商），高德为自采路网；道路名一致率")
    lines.append("   反映的是数据差距而非架构正确性。")
    lines.append("2. 道路口径已对齐：rgeo 取半径 300m 内的全部街道候选（任意排名，含被 POI")
    lines.append("   挤出 top1 的街道），与高德 road_list（其路网 ~300m 近邻）同口径比较。")
    lines.append("3. event-frontend 将 maplibre（WGS84 底图）坐标直接透传给高德（GCJ02 体系），")
    lines.append("   存在约 500m 系统性偏移；本报告按正确口径（已转 GCJ02）对比。")
    return "\n".join(lines) + "\n"


def main() -> int:
    ap = argparse.ArgumentParser(description="rgeo vs 高德 rgeo diff")
    ap.add_argument("--base", default="http://127.0.0.1:3000")
    ap.add_argument("--out", default="data/diff/amap_diff_report.md")
    ap.add_argument("--points", help="自定义点集 JSON 文件（[{name,cat,lng,lat},...]）")
    ap.add_argument("--sleep", type=float, default=0.3, help="高德请求间隔（秒）")
    args = ap.parse_args()

    points: list[dict[str, Any]]
    if args.points:
        points = json.loads(Path(args.points).read_text(encoding="utf-8"))
        print(f"加载自定义点集 {len(points)} 个")
    else:
        points = DEFAULT_POINTS

    rows: list[Row] = []
    for i, p in enumerate(points, 1):
        row = diff_row(p, args.base)
        rows.append(row)
        print(
            f"[{i:>2}/{len(points)}] {p['name']:<12} "
            f"区县:{verdict_mark(row.district_verdict)} "
            f"({row.ours.district or '空'} vs {row.amap.district or '空'})  "
            f"道路:{verdict_mark(row.road_verdict)}"
        )
        time.sleep(args.sleep)

    meta = {"time": time.strftime("%Y-%m-%d %H:%M:%S"), "base": args.base}
    report = build_report(rows, meta)

    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(report, encoding="utf-8")
    print(f"\n报告已写入 {out}")

    dist_eq = sum(1 for r in rows if r.district_verdict == "eq")
    print(f"区县级一致率：{dist_eq}/{len(rows)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
