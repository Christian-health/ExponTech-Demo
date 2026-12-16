#!/usr/bin/env bash
# 单测层（delivery 工作流的确定性脚本）：go test，-count=1 关闭结果缓存。

# shell 严格模式：-e 任一命令失败立即退出（测试失败即脚本失败，工作流据此进入 failure-triage）
set -euo pipefail

# 切到脚本所在目录的上一级，即仓库根目录
cd "$(dirname "$0")/.."

# -count=1 强制重跑全部用例，不读 go test 的成功缓存——
# 避免"上次通过"被当成"这次通过"；"$@" 透传额外参数（如 -run <用例名>、-v）
echo "[test] go test ./... -count=1 $*"
go test ./... -count=1 "$@"
