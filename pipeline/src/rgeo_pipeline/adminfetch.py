"""DataV 行政区划 GeoJSON 递归下载（需外网，可挂代理后运行）。

层级：100000（全国）→ 省 → 市，`{code}_full.json` 为含下级的 FeatureCollection。
坐标为 GCJ02，Go 侧导入时统一转 WGS84（rgeo.import.admin_gcj02 默认 true）。
"""

from __future__ import annotations

import json
import urllib.error
import urllib.request
from pathlib import Path

BASE_URL = "https://geo.datav.aliyun.com/areas_v3/bound/{code}_full.json"

_TIMEOUT = 30

# 直连 opener：显式绕过系统代理（本机 http_proxy 可能指向未启动的本地代理）
_opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def fetch_admin(out_dir: Path, max_depth: int = 2) -> list[Path]:
    """递归下载全国 → 省 → 市 的 full 文件，返回落盘路径列表。

    depth: 0=仅全国, 1=+省, 2=+市（区县按需对各省再拉）。
    """
    out_dir.mkdir(parents=True, exist_ok=True)
    saved: list[Path] = []

    def fetch(code: int, depth: int) -> None:
        if depth > max_depth:
            return
        path = out_dir / f"{code}_full.json"
        if not path.exists():
            url = BASE_URL.format(code=code)
            try:
                with _opener.open(url, timeout=_TIMEOUT) as resp:
                    data = resp.read()
            except urllib.error.HTTPError as e:
                # 无边界数据的区划（如台湾 710000）返回 404，跳过
                print(f"skip {code}: HTTP {e.code}")
                return
            text = data.decode("utf-8")
            # 404 时 DataV 返回非 JSON 错误体
            if not text.lstrip().startswith("{"):
                print(f"skip {code}: non-json response")
                return
            path.write_text(text, encoding="utf-8")
            print(f"saved {path.name}")
        saved.append(path)

        try:
            fc = json.loads(path.read_text(encoding="utf-8"))
        except json.JSONDecodeError:
            return
        for feat in fc.get("features", []):
            child = feat.get("properties", {}).get("adcode")
            if isinstance(child, int) and child != code:
                fetch(child, depth + 1)

    fetch(100000, 0)
    return saved
