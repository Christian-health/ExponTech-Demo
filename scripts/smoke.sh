#!/usr/bin/env bash
# API 冒烟验证：静态页、平台 API、Prometheus/Alertmanager 转发、webhook 事件闭环。
# 任一断言失败即非零退出（delivery 工作流据此进入 failure-triage）；
# 文档 docs/api.md 声称的行为与这里的断言一一对应，改实现要先过本脚本。
set -euo pipefail

# 切到仓库根目录
cd "$(dirname "$0")/.."

# 目标地址：8080 是平台（API+静态页），5001 是 Alertmanager webhook 入口
BASE=http://127.0.0.1:8080
HOOK=http://127.0.0.1:5001
pass=0
fail=0

# code：只取 HTTP 状态码（-o /dev/null 丢弃响应体，-w 输出 %{http_code}）
code() { curl -s -o /dev/null -m 5 -w '%{http_code}' "$@"; }
# body：取完整响应体（用于 grep 关键字段）
body() { curl -s -m 5 "$@"; }

# expect_code <名称> <期望状态码> <curl参数...>：断言状态码，"${@:3}" 即第 3 个起的参数原样传给 curl
expect_code() {
  local got
  got=$(code "${@:3}")
  if [[ $got == "$2" ]]; then
    echo "  PASS  $1 ($got)"; pass=$((pass + 1))
  else
    echo "  FAIL  $1 期望 HTTP $2 实际 $got"; fail=$((fail + 1))
  fi
}

# expect_contains <名称> <期望片段> <响应体>：断言响应体含关键内容（grep -q 静默匹配）
expect_contains() {
  if grep -q -- "$2" <<<"$3"; then
    echo "  PASS  $1"; pass=$((pass + 1))
  else
    echo "  FAIL  $1 未命中片段：$2"; fail=$((fail + 1))
  fi
}

echo "[smoke] 目标 $BASE / $HOOK"

# ---- 静态页：首页可访问且含平台名，两个前端资源存在（index.html 引用完整性）----
expect_code  "静态首页"                        200 "$BASE/"
expect_contains "静态首页内容" "ExponTech" "$(body "$BASE/")"
expect_code  "app.js"                          200 "$BASE/app.js"
expect_code  "style.css"                       200 "$BASE/style.css"

# ---- 平台自身 API：模块清单、组件健康、未知路径的 JSON 404 兜底 ----
expect_contains "features 列表" '"name":"metrics"' "$(body "$BASE/api/v1/features")"
expect_contains "status 全组件健康" '"ok":true' "$(body "$BASE/api/v1/status")"
expect_contains "未知 API 路径返回 JSON 404" '"code":"NOT_FOUND"' "$(body "$BASE/api/v1/nonexistent")"

# ---- Prometheus 转发：即时查询 + 带时间窗的范围查询 ----
expect_code  "即时查询 /metrics/query"         200 "$BASE/api/v1/metrics/query?query=up"
expect_contains "即时查询应答为 Prom 格式" '"status":"success"' \
  "$(body "$BASE/api/v1/metrics/query?query=up")"

# 范围查询窗口取"最近 10 分钟"（start/end 用 epoch 秒）
end=$(date +%s); start=$((end - 600))
expect_contains "范围查询 /metrics/range" '"status":"success"' \
  "$(body "$BASE/api/v1/metrics/range?query=node_load1&start=$start&end=$end&step=15s")"

# ---- Alertmanager 转发：活跃告警列表 ----
expect_code  "活跃告警 /alerts"                200 "$BASE/api/v1/alerts"

# ---- 静默接口参数校验（空 body 应被 BFF 拦截并返回 400，不触达上游）----
expect_code  "silences 空 body 返回 400"       400 -X POST "$BASE/api/v1/alerts/silences"
expect_contains "silences 空 body 错误码" 'EMPTY_BODY' \
  "$(body -X POST "$BASE/api/v1/alerts/silences")"

# ---- 占位模块统一语义：501 + 平台文案（前端 toast 直接展示该 message）----
expect_code  "占位模块返回 501"                501 -X POST "$BASE/api/v1/features/users/actions"
expect_contains "占位模块文案" '还在开发中' \
  "$(body -X POST "$BASE/api/v1/features/users/actions")"

# ---- webhook 事件闭环：注入一条测试告警 → 事件列表可见 ----
payload='{"version":"4","groupKey":"smoke","status":"firing","receiver":"web.hook","alerts":[{"status":"firing","labels":{"alertname":"SmokeTestAlert","instance":"smoke-local","severity":"warning"},"annotations":{"summary":"smoke 注入的测试事件"},"fingerprint":"smoke-test-001"}]}'
expect_contains "webhook 接收" '"accepted":1' \
  "$(body -X POST -H 'Content-Type: application/json' -d "$payload" "$HOOK/")"
expect_contains "事件已入库（/api/v1/events 可查）" 'SmokeTestAlert' \
  "$(body "$BASE/api/v1/events?limit=50")"

# 汇总结果；脚本的退出码即本行的结果——fail>0 时整体失败（工作流感知）
echo "[smoke] 结果：PASS=$pass FAIL=$fail"
[[ $fail -eq 0 ]]
