#!/usr/bin/env bash
# 环境预检数据采集（delivery 工作流 env-preflight 阶段的确定性数据层）：
# 采集 Go 工具链、git 版本与四个组件（BFF / Prometheus / Alertmanager / node_exporter）的连通性，
# 结果写入 runs/env-facts.json；任一组件异常则非零退出。
#   - 原则：用事实判定环境是否就绪，不猜；本脚本只采集，不修复（启动 BFF 除外，用 run.sh）。

# shell 严格模式：-e 失败即退；-u 未定义变量报错；-o pipefail 管道失败传导
set -euo pipefail

# 切到仓库根目录；确保 runs/ 存在（产物目录，gitignore 掉）
cd "$(dirname "$0")/.."
mkdir -p runs

# http_code <url>：探测 HTTP 接口，返回状态码；连不上（超时/拒绝）输出 000 而不是让脚本中断
http_code() { curl -s -o /dev/null -m 3 -w '%{http_code}' "$1" 2>/dev/null || echo 000; }

# tcp_ok <host> <port>：bash 内建 /dev/tcp 做纯 TCP 连通探测（node_exporter 无 ready 探针可用），
# 外层 timeout 2 防止对不在线主机长时间等待
tcp_ok()    { (timeout 2 bash -c "</dev/tcp/$1/$2") 2>/dev/null && echo true || echo false; }

# ---- 采集环境事实 ----
now=$(date -u +%Y-%m-%dT%H:%M:%SZ)                                   # 采集时间（UTC）
rev=$(git rev-parse --short HEAD 2>/dev/null || echo unknown)        # 当前 git 提交（未初始化仓库时为 unknown）
gov=$(go version 2>/dev/null | awk '{print $3}' || echo unknown)     # Go 工具链版本（如 go1.27.5）
bff=$(http_code http://127.0.0.1:8080/api/v1/features)               # BFF：features 接口恒 200，不依赖上游健康
prom=$(http_code http://127.0.0.1:9090/-/ready)                      # Prometheus 官方就绪探针
am=$(http_code http://127.0.0.1:9093/-/ready)                        # Alertmanager 官方就绪探针
node=$(tcp_ok 127.0.0.1 9100)                                        # node_exporter：TCP 可连即可
bffpid=$(cat runs/bff.pid 2>/dev/null || echo "")                    # run.sh 记录的 BFF 进程号（可能为空）

# 用 jq -n --arg 把以上事实组装成结构化 JSON 写入 runs/env-facts.json：
#   - tonumber? // 0：探测结果安全转数字（"000" 等异常值兜底为 0）
#   - 每个组件同时给出原始值与布尔 ok，消费方（skill / 人工）可直接读 ok
jq -n \
  --arg now "$now" --arg rev "$rev" --arg go "$gov" \
  --arg bff "$bff" --arg prom "$prom" --arg am "$am" --arg node "$node" \
  --arg bffpid "$bffpid" \
  '{
    checkedAt: $now,
    git: {head: $rev},
    toolchain: {go: $go},
    components: {
      bff:          {kind: "http", expect: "200", code: ($bff | tonumber? // 0),  ok: ($bff == "200")},
      prometheus:   {kind: "http", expect: "200", code: ($prom | tonumber? // 0), ok: ($prom == "200")},
      alertmanager: {kind: "http", expect: "200", code: ($am | tonumber? // 0),   ok: ($am == "200")},
      nodeExporter: {kind: "tcp",  tcp: ($node == "true"),                          ok: ($node == "true")}
    },
    bffPid: ($bffpid | tonumber? // null)
  }' > runs/env-facts.json

# 回显采集结果，便于交互式查看
cat runs/env-facts.json

# 汇总结论：所有组件 ok 才为 true；jq 的 all() 聚合布尔数组
ok=$(jq '[.components[].ok] | all' runs/env-facts.json)
echo "[env-facts] verdict=$ok -> runs/env-facts.json"

# 脚本退出码即预检结论：true→0（通过），false→1（工作流据此判定环境未就绪）
[[ $ok == "true" ]]
