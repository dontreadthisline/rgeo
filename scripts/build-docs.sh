#!/usr/bin/env bash
# build-docs.sh — rgeo 设计之书构建 (quarto + 本地 katex)
# 验证项: 页面数、零外网 CDN 引用
set -euo pipefail
cd "$(dirname "$0")/.."

QUARTO_BIN="${QUARTO_BIN:-quarto}"
if ! command -v "$QUARTO_BIN" >/dev/null 2>&1; then
  echo "错误: 未找到 quarto。安装: brew install quarto" >&2
  exit 1
fi

cd docs-book
"$QUARTO_BIN" render

# ---- 入口置换：落地页成为站点根，书首页改名 book.html ------------------------
# quarto preview / 静态部署的根路由是输出目录的 index.html——
# 置换后访问 / 即落地页，书从 book.html 进入。
mv book/index.html book/book.html
mv book/landing.html book/index.html
python3 - <<'PYTHON'
import json
from pathlib import Path
import re
from urllib.parse import unquote

book = Path('book')
pages = {}
for path in book.glob('*.html'):
    if path.name == 'index.html':
        continue
    html = re.sub(r'href="(\./)?index\.html(?=["#])', r'href="\1book.html', path.read_text())
    path.write_text(html)
    pages[path.name] = set(re.findall(r'\bid="([^"]+)"', html))
search = book / 'search.json'
items = json.loads(search.read_text())
for item in items:
    for key in ('href', 'objectID'):
        if key in item:
            item[key] = re.sub(r'^(\./)?index\.html(?=#|$)', 'book.html', item[key])
    path, _, anchor = item['href'].partition('#')
    ids = pages[path.removeprefix('./')]
    if anchor and unquote(anchor) not in ids:
        raise SystemExit(item['href'])
search.write_text(json.dumps(items, ensure_ascii=False))
print(f'全部 {len(items)} 个搜索目标有效')
PYTHON

# ---- 产物验证 ---------------------------------------------------------------
# 注意: grep 无匹配返回 1，在 pipefail 下会静默杀掉脚本——必须 || true 兜住返回码
pages=$({ ls book/*.html 2>/dev/null || true; } | wc -l | tr -d ' ')
if [ "$pages" -lt 10 ]; then
  echo "错误: 预期至少 10 个页面（落地 + book 首页 + 8 章），实际 $pages" >&2
  exit 1
fi
echo "页面数: $pages ✓（入口置换完成：/ 即落地页）"

cdn=$({ grep -rlE 'https://cdn|https://unpkg|https://jsdelivr' book/*.html 2>/dev/null || true; } | wc -l | tr -d ' ')
if [ "$cdn" -ne 0 ]; then
  echo "错误: 发现 $cdn 个页面引用外网 CDN" >&2
  exit 1
fi
echo "零外网 CDN 引用 ✓"

if [ -f book/resources/libs/katex/katex.min.js ]; then
  echo "katex 随书打包 ✓"
else
  echo "警告: 未发现随书 katex（数学公式将无法离线渲染）" >&2
fi
echo "构建完成: docs-book/book/index.html"
