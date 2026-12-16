#!/usr/bin/env bash
# 停止由 ./scripts/run.sh 启动的 BFF（依据 runs/bff.pid，先优雅退出，超时再 SIGKILL）。

# shell 严格模式：-e 失败即退；-u 未定义变量报错；-o pipefail 管道失败传导
set -euo pipefail

# 切到仓库根目录（pid 文件按相对路径 runs/bff.pid 查找）
cd "$(dirname "$0")/.."

# pid 文件不存在 → BFF 不是本脚本体系启动的（或早已停止），无事可做、正常退出
pidfile=runs/bff.pid
if [[ ! -f $pidfile ]]; then
  echo "[stop] 未找到 $pidfile（BFF 可能未通过 ./scripts/run.sh 启动）"
  exit 0
fi

# 读取 run.sh 记录的进程号
pid=$(cat "$pidfile")
if kill -0 "$pid" 2>/dev/null; then
  # kill -0 只探测进程存在、不发真正信号；还活着才需要停
  # 先发 SIGTERM：BFF 捕获信号后走优雅退出（signal.NotifyContext → 双 HTTP Server Shutdown、5s 排空）
  kill "$pid"
  # 最多再等 5 秒（50 次 × 0.1s）让进程自行退出
  for _ in $(seq 1 50); do
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.1
  done
  # 5 秒后仍存活 → 优雅退出卡住，SIGKILL 强杀（进程来不及清理，demo 场景可接受）
  if kill -0 "$pid" 2>/dev/null; then
    echo "[stop] 优雅退出超时，发送 SIGKILL"
    kill -9 "$pid" 2>/dev/null || true
  fi
  echo "[stop] bff 已停止 (pid=$pid)"
else
  # pid 文件在但进程已不在：属于上次异常退出留下的残留记录
  echo "[stop] pid=$pid 已不在运行"
fi

# 清理 pid 文件，避免下次误判"已在运行"
rm -f "$pidfile"
