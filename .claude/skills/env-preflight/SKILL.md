---
name: env-preflight
description: 环境预检：用 env-facts 脚本采集 Go 工具链、git 与四个组件（BFF/Prometheus/Alertmanager/node_exporter）的连通性事实，判定演示/发布环境是否就绪。当用户要求"环境预检 / 检查环境 / env preflight"时使用。
---

# 环境预检（env-preflight）

用事实判定环境是否就绪，不用"应该没问题"。

## 步骤

1. **确定性数据层**：运行 `./scripts/env-facts.sh`。
   它写 `runs/env-facts.json`：git head、go 版本、四个组件的探测结果
   （BFF / Prometheus / Alertmanager 走 HTTP 探测，node_exporter 走 TCP 探测）。
2. **解读**：逐组件给出 ok / 失败原因。BFF 的探测口径是 `/api/v1/features`
   （恒 200，不依赖上游健康）——BFF 未启动时先跑 `./scripts/run.sh`（幂等启动）。
3. **判定**：
   - 全部 ok → 输出"环境就绪"，放行后续阶段；
   - 任一失败 → 输出"环境未就绪 + 失败组件 + 处置建议（run.sh / 检查上游服务）"，
     并转入 failure-triage skill。
4. **留痕**：结论（含失败项）追加到 `runs/<id>.json` 的 env-preflight 段。

## 边界

- 只采集与判定，不自动修复环境（启动 BFF 除外——run.sh 本来就是幂等启动入口）。
- 不改 Prometheus / Alertmanager 配置。
