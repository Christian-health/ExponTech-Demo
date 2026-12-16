# Agent Skill 开发指南（以本仓库 5 个 Skill 为例）

本仓库的 `.claude/skills/` 是一套可复用的 AI 研发工作流资产：
每个 Skill 是一个独立能力包，`delivery` 命令把它们编排成端到端交付链路。

## Skill 的结构

```
.claude/skills/<name>/SKILL.md
---
name: <kebab-case 名称，与目录一致>
description: 一句话能力描述 + 触发词（何时使用）。description 决定模型是否选中该 skill。
---
正文：步骤、边界、留痕约定
```

要点：

- **description 是路由器**：写清楚"做什么 + 什么时候用"，模型据此自动匹配；
  正文只写给"已经被选中"的执行者看。
- **步骤可执行**：优先引用确定性脚本（scripts/*.sh），把"跑什么命令、读哪个文件、
  怎么判定"写成机器可复核的清单，避免自由发挥。
- **写明边界**：只做什么、不做什么（例如 change-analysis "只分析，不修复"），
  防止能力越界。
- **留痕约定**：产出写到 `runs/<id>.json` 的对应段，供工作流恢复与报告生成。

## 本仓库的 5 个 Skill

| Skill | 职责 | 依赖的确定性脚本 |
|---|---|---|
| change-analysis | 变更简报：改动面 / 影响面 / 风险清单 | git diff（只读） |
| code-review | 正确性评审：先跑构建/单测，再按清单逐项过 | build.sh、test.sh |
| env-preflight | 环境就绪判定：四组件连通性事实 | env-facts.sh |
| release-check | 发布预检：五步串联验证 + 人工确认 gate | build/test/run/smoke/metrics-eval |
| failure-triage | 失败排障：按阶段定位根因，最小修复建议 | env-facts.sh、metrics-eval.sh、bff.log |

设计上的分工：**脚本负责事实**（构建结果、HTTP 探测、指标新鲜度），
**Skill 负责判断**（风险标注、根因归类、是否放行）；
脚本输出进 `runs/*.json`，Skill 消费并给出结论。

## delivery 命令的编排契约

`.claude/commands/delivery.md` 定义了阶段链与状态文件：

1. 阶段顺序固定：change-analysis → code-review → build/test → smoke →
   env-preflight → release-check（人工 gate）→ 评估报告；
2. `runs/<id>.json` 记录每阶段 status/durationMs/detail，中断可恢复
   （从最后一个非 pass 阶段续跑）；
3. 任一阶段失败进入 failure-triage，修复后从失败阶段重跑；
4. 人工确认 gate 是唯一人工环节：未全绿不得提问，未确认不得写 release 记录。

## 写新 Skill 的检查单

- [ ] name 与目录一致，description 含触发词；
- [ ] 步骤引用的脚本确实存在且幂等；
- [ ] 声明了输入、输出、留痕位置；
- [ ] 写了"边界"一节（不做什么）；
- [ ] 单独可用（不依赖 delivery 也能被正确触发与执行）。
