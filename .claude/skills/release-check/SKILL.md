---
name: release-check
description: 发布预检：构建→单测→冒烟→指标评估的串联验证，最终停在人工确认 gate（发布与否由人决定）。当用户要求"发布预检 / release check / 能否交付"时使用。
---

# 发布预检（release-check）

构建 → 单测 → 冒烟 → 指标评估的串联验证，最后停在**人工确认 gate**：
脚本与 agent 都不替人做发布决定。

## 步骤

1. **自动化验证（串联，任一失败即停）**：
   1. `./scripts/build.sh`        —— vet + build
   2. `./scripts/test.sh`         —— 单测（-count=1）
   3. `./scripts/run.sh`          —— 幂等启动 BFF
   4. `./scripts/smoke.sh`        —— API 冒烟（17 项断言）
   5. `./scripts/metrics-eval.sh` —— 五面板指标评估（有样本且样本新鲜）
2. **汇总**：五项全绿 → 出预检摘要（版本事实 + 验证矩阵 + 指标评估 verdict）。
   任一失败 → 转 failure-triage skill，预检中止。
3. **人工确认 gate**：向用户明确提问"是否发布？"（用 AskUserQuestion 工具提问，
   选项：确认发布 / 放弃）。这是工作流中唯一由人决策的环节——agent 只呈报事实，不代做决定。
4. **留痕**：验证结果与人工决定（确认 / 放弃）记录到 `runs/<id>.json` 的 release-check 段；
   确认后写 `runs/release-<id>.md` 交付记录（含版本事实、验证矩阵、确认时间）。

## gate 规则

- 自动化验证未全绿时，不得请求人工确认（先修到全绿）。
- 人工未确认前，不执行任何发布动作（本 demo 的"发布"= 确认交付记录，无真实发布管道）。
