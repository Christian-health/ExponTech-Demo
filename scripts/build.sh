#!/usr/bin/env bash
# 构建层（delivery 工作流的确定性脚本）：go vet + go build，产物 backend/bin/bff。

# shell 严格模式：-e 任一命令失败立即退出；-u 引用未定义变量报错；-o pipefail 管道任一环节失败整条算失败
set -euo pipefail

# 切到脚本所在目录的上一级，即仓库根目录（保证 go 命令作用于整个模块）
cd "$(dirname "$0")/.."

# vet 先行：静态检查（可疑结构、printf 格式串、锁值拷贝等）不通过就不进入编译
echo "[build] go vet ./..."
go vet ./...

echo "[build] go build ./backend/cmd/bff"
# 确保产物目录存在（backend/bin/ 在 .gitignore 中，克隆后不存在）
mkdir -p backend/bin
# 编译主程序；任一包编译失败时由 set -e 直接退出并保留编译器报错
go build -o backend/bin/bff ./backend/cmd/bff

echo "[build] OK -> backend/bin/bff"
