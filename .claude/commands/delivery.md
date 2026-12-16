---
description: 端到端交付工作流：变更分析 → 代码评审 → 构建/单测 → 冒烟 → 环境预检 → 发布预检（人工确认）→ 评估报告；任一阶段失败自动进入 failure-triage。
---

# delivery —— AI 研发交付工作流

以工作流 ID `<id>`（`date +%Y%m%d-%H%M%S`）贯穿全程，状态记录于 `runs/<id>.json`，
最终报告 `runs/report-<id>.md`。所有脚本都从仓库根目录运行。

## 状态文件契约

`runs/<id>.json` 顶层结构：

```json
{
  "id": "<id>",
  "startedAt": "...",
  "currentStage": "...",
  "stages": { "<stage>": { "status": "pass|fail|skipped", "durationMs": 0, "detail": "..." } }
}
```

每阶段开始时更新 `currentStage`，结束时写入该阶段的 status / durationMs / detail
（可用 `jq` 就地更新）。中断恢复时：读取该文件，从最后一个非 pass 阶段继续。

## 阶段链（顺序执行）

1. **change-analysis**：按 change-analysis skill 产出变更简报；风险清单供第 2 阶段复用。
2. **code-review**：按 code-review skill 评审；must-fix 发现 → 先修复再重跑本阶段。
3. **构建 / 单测**：`./scripts/build.sh` && `./scripts/test.sh`。
4. **冒烟**：`./scripts/run.sh`（幂等启动）→ `./scripts/smoke.sh`。
5. **env-preflight**：按 env-preflight skill 执行（`./scripts/env-facts.sh` + 判定）。
6. **release-check**：按 release-check skill 执行（`./scripts/metrics-eval.sh` +
   汇总 + **人工确认 gate**——必须用 AskUserQuestion 提问"是否发布"，不得跳过或代答）。
7. **评估报告**：全部通过后生成 `runs/report-<id>.md`：
   - 阶段矩阵（各阶段 status + durationMs）；
   - 变更简报要点与评审发现；
   - 环境事实（env-facts.json 摘录）与指标评估 verdict（metrics-eval.json 摘录）；
   - 人工确认记录（确认人 / 时间）。

## 失败路径

任一阶段失败：记录失败（status=fail + 原始输出摘要）→
按 failure-triage skill 排障 → 根因与修复动作写入 `runs/<id>.json` →
修复后**从失败阶段重跑**（前序 pass 阶段不重复执行）。
排障结论若为"脚本断言口径错误"，修脚本而非改实现，并在报告里注明。

## 约束

- 不跳过任何阶段，不因连续失败而放宽断言。
- 人工确认 gate 是唯一人工环节：未全绿不得提问，未确认不得写 release 记录。
- 每阶段结束后向用户输出一行进度（阶段名 + 结果 + 耗时）。
