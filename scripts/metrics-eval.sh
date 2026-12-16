#!/usr/bin/env bash
# 指标评估（delivery 工作流发布预检的确定性数据层）：
# 对前端五个面板所用的 PromQL 逐条执行即时查询，断言「有样本且样本新鲜」，
# 结果写入 runs/metrics-eval.json；任一面板不满足则非零退出。
#   - 依据 env BFF_BASE 可指向其它 BFF 实例（默认 http://127.0.0.1:8080）
#   - 逻辑主体是内嵌 Python（标准库，无第三方依赖）：比 bash 更适合做 JSON 解析与数值比较

# shell 严格模式：-e 失败即退；heredoc 里 Python 的退出码就是本脚本的退出码
set -euo pipefail

# 切到仓库根目录；确保 runs/（产物目录）存在
cd "$(dirname "$0")/.."
mkdir -p runs

# 把 BFF 地址作为 argv[1] 传给 Python；heredoc 用 <<'PY'（单引号）禁止 shell 展开，
# 保证 $ 等符号按 Python 原义执行
python3 - "${BFF_BASE:-http://127.0.0.1:8080}" <<'PY'
import json
import sys
import time
import urllib.parse
import urllib.request

base = sys.argv[1].rstrip("/")
now = time.time()
FRESH_LIMIT = 120  # 秒；node_exporter 抓取间隔 8s，超过 2 分钟视为数据过期

# PANELS：面板名 → 面板实际使用的 PromQL（与 web/static/app.js 中 CHART_DEFS 保持一致；
# up{job="node_exporter"} 是兜底检查：抓取目标本身必须健康）
PANELS = [
    ("cpu",      '100 * (1 - avg by (instance) (rate(node_cpu_seconds_total{mode="idle"}[2m])))'),
    ("mem",      '100 * (1 - node_memory_MemAvailable_bytes / node_memory_MemTotal_bytes)'),
    ("io-read",  'sum(rate(node_disk_read_bytes_total[2m]))'),
    ("io-write", 'sum(rate(node_disk_written_bytes_total[2m]))'),
    ("net-rx",   'sum(rate(node_network_receive_bytes_total{device!="lo"}[2m]))'),
    ("net-tx",   'sum(rate(node_network_transmit_bytes_total{device!="lo"}[2m]))'),
    ("rootfs",   '100 * (1 - node_filesystem_avail_bytes{mountpoint="/",fstype!~"tmpfs|overlay|squashfs"}'
                 ' / node_filesystem_size_bytes{mountpoint="/",fstype!~"tmpfs|overlay|squashfs"})'),
    ("up",       'up{job="node_exporter"}'),
]

checks = []
all_ok = True
for name, expr in PANELS:
    # 经 BFF 的转发接口执行即时查询（与前端同一条链路，顺带验证转发可用）
    url = f"{base}/api/v1/metrics/query?query={urllib.parse.quote(expr)}"
    try:
        with urllib.request.urlopen(url, timeout=5) as r:
            data = json.load(r)
        # 即时查询应答：data.result = [{"metric": {...}, "value": [ts, "数值"]}, ...]
        result = data.get("data", {}).get("result", [])
        samples = len(result)
        age = None
        if result:
            ts = result[0].get("value", [None])[0]      # 取第一条样本的时间戳
            if ts:
                age = round(now - float(ts), 1)         # 样本年龄 = 当前时间 - 样本时间
        # 判定：无样本 → 失败；样本年龄超过上限 → 失败（演示时曲线会是"死数据"）
        if samples == 0:
            ok, reason = False, ["无样本（target 未抓取或表达式无匹配）"]
        elif age is not None and age >= FRESH_LIMIT:
            ok, reason = False, [f"样本过期 {age}s >= {FRESH_LIMIT}s"]
        else:
            ok, reason = True, []
    except Exception as e:  # noqa: BLE001 —— 评估脚本要把任何失败归因为 FAIL
        samples, age, ok, reason = 0, None, False, [f"请求失败: {e}"]
    all_ok = all_ok and ok
    checks.append({
        "panel": name, "query": expr, "samples": samples,
        "sampleAgeSec": age, "ok": ok, "reason": reason,
    })

# 汇总写入 runs/metrics-eval.json 并回显；verdict = 全部面板通过与否
out = {
    "checkedAt": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
    "base": base,
    "freshnessLimitSec": FRESH_LIMIT,
    "checks": checks,
    "verdict": "pass" if all_ok else "fail",
}
with open("runs/metrics-eval.json", "w") as f:
    json.dump(out, f, ensure_ascii=False, indent=2)
print(json.dumps(out, ensure_ascii=False, indent=2))
sys.exit(0 if all_ok else 1)
PY
