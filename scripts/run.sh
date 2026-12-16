#!/usr/bin/env bash
# 构建并启动 BFF（:8080 平台 API + 静态页；:5001 接收 Alertmanager webhook）。
# 幂等：已在运行则跳过；就绪判定用 /api/v1/features（恒 200，不依赖上游健康）。

# shell 严格模式：-e 任一命令失败立即退出；-u 引用未定义变量报错；-o pipefail 管道任一环节失败整条算失败
set -euo pipefail

# 切到脚本所在目录的上一级，即仓库根目录（保证后面 go build 与相对路径都正确）
cd "$(dirname "$0")/.."

# 创建运行时目录（pid / 日志）与构建产物目录，已存在则跳过
mkdir -p runs backend/bin

# 幂等检查：curl -sf（-s 静默、-f 把 HTTP 错误码当失败）-m 2（2 秒超时），
# 探测 features 接口（恒 200、不依赖上游健康）；能通说明 BFF 已在运行，直接跳过
if curl -sf -m 2 http://127.0.0.1:8080/api/v1/features >/dev/null 2>&1; then
  echo "[run] BFF 已在运行（http://127.0.0.1:8080），跳过启动"
  exit 0
fi

echo "[run] go build ./backend/cmd/bff"
# 编译 BFF 主程序，输出二进制到 backend/bin/bff；编译失败时 set -e 会直接退出
go build -o backend/bin/bff ./backend/cmd/bff

echo "[run] start bff (:8080 / :5001)"
# nohup 后台启动 BFF（不挂断、随终端关闭存活），stdout/stderr 全部追加到 runs/bff.log
nohup ./backend/bin/bff >> runs/bff.log 2>&1 &
# $! 是刚放到后台的进程 PID
pid=$!
# 把 PID 写入 runs/bff.pid，供 stop.sh 精准停止（不做全局 pkill）
echo "$pid" > runs/bff.pid

# 就绪轮询：最多 50 次 × 0.2s ≈ 10 秒，等 /api/v1/features 变为可访问
for _ in $(seq 1 50); do
  # 能拿到 200 说明服务已就绪，打印入口信息后成功退出
  if curl -sf -m 2 http://127.0.0.1:8080/api/v1/features >/dev/null 2>&1; then
    echo "[run] bff ready  pid=$pid  log=runs/bff.log"
    echo "       平台:    http://127.0.0.1:8080"
    echo "       webhook: 127.0.0.1:5001 (Alertmanager receiver: web.hook)"
    exit 0
  fi
  # kill -0 只探测进程是否存活、不发真正信号；进程已退出 → 启动失败，打印日志尾部
  if ! kill -0 "$pid" 2>/dev/null; then
    echo "[run] bff 进程退出，日志尾部："
    tail -20 runs/bff.log
    exit 1
  fi
  # 未就绪且进程还活着：等 0.2 秒再探
  sleep 0.2
done

# 走到这里说明 10 秒内始终未就绪：按启动失败处理，打印日志尾部供排障
echo "[run] 等待就绪超时，日志尾部："
tail -20 runs/bff.log
exit 1
