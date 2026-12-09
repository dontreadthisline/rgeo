# rgeo 任务入口
# 用法: cd rgeo && just docs / just serve-docs / just test

default: docs

# 构设计之书 (quarto render + 产物验证: 页面数 / 零外网 CDN / katex 打包)
docs:
    ./scripts/build-docs.sh

# 后台预览书 (先构建再预览, 幂等)
# 入口: 落地页 http://localhost:4888/docs-book/landing.html（端口独立于 event-platform 4868 与 py-osr 4878）
serve-docs: docs
    @lsof -tiTCP:4888 -sTCP:LISTEN | xargs kill 2>/dev/null || true
    (python3 -m http.server 4888 --directory . --bind 127.0.0.1 > /dev/null 2>&1 &)
    sleep 1
    @echo "落地页: http://localhost:4888/docs-book/landing.html"
    @echo "书:     http://localhost:4888/docs-book/book/index.html"

# 改 qmd 自动重渲染的交互式预览 (quarto 原生, 独立端口)
watch:
    cd docs-book && quarto preview --port 4889

# 停止后台预览
stop:
    lsof -tiTCP:4888 -sTCP:LISTEN | xargs kill 2>/dev/null || echo "无运行实例"

# Go 测试（工具链隔离入口，勿直接用 go 命令）
test:
    ./scripts/go.sh test ./...

# Python pipeline 测试与类型检查
test-pipeline:
    cd pipeline && uv run pytest -q && uv run mypy src/
