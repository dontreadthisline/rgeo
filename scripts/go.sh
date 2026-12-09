#!/bin/sh
# rgeo 项目级 Go 环境隔离入口。
#
# 背景：
# 1. 本项目的依赖（goravel/framework v1.18、golang/geo）要求 go >= 1.25，
#    高于本机 go 1.24。GOTOOLCHAIN=auto 让 go 自动把所需工具链下载到
#    ~/go/pkg/mod（增量缓存，不改系统、不改全局 go env、不动已导出的变量）。
# 2. toolchain 模块的校验强制走 checksum database（go.sum 不允许记录
#    toolchain），全局 GOSUMDB=off 会使其必败，故显式置 sum.golang.org
#    （经 goproxy.cn 的 sumdb 代理访问，结果缓存在本地）。
#
# 本脚本对进程环境显式覆盖 GOTOOLCHAIN/GOSUMDB（进程 env 优先级最高），
# 其余配置走仓库内 .go.env。
#
# 用法与 go 完全一致：
#   ./scripts/go.sh build ./...
#   ./scripts/go.sh test ./...
#   ./scripts/go.sh run . serve
#   ./scripts/go.sh run . artisan rgeo:migrate
cd "$(dirname "$0")/.." || exit 1
exec env \
    GOENV="$PWD/.go.env" \
    GOTOOLCHAIN=auto \
    GOSUMDB=sum.golang.org \
    go "$@"
