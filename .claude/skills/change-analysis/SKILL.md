---
name: change-analysis
description: 分析当前未提交/分支上的变更，产出风险标注的变更简报，是 delivery 工作流的第一阶段。当用户要求"分析变更 / 变更分析 / change analysis"时使用。
---

# 变更分析（change-analysis）

把"这次改了什么"变成一份可评审的变更简报：改动面、影响面、风险点。

## 输入

- 仓库当前工作区（未提交变更），或用户指定的分支/提交范围（如 `main..<branch>`）。
- 无仓库时退化为"本轮会话改动过的文件清单"。

## 步骤

1. **圈定范围**：`git status --short` + `git diff --stat`（或与 main 的 diff）。无 git 历史时，用会话中编辑过的文件清单。
2. **读改动**：逐个文件读 diff，重点：
   - `backend/`：路由/错误映射/并发结构（Store 锁、Upstream 超时）等语义变化；
   - `web/static/app.js`：新增数据依赖（API/查询）、错误处理路径；
   - `scripts/` 与 `.claude/`：工作流脚本行为变化（冒烟断言、评估阈值）；
   - `docs/`：是否与实现脱节（声称的接口/行为已不存在）。
3. **标注风险**（每条给 file:line 与理由，不给结论性套话）：
   - API 契约变化（路径、参数、错误码、响应结构）；
   - 错误映射变化（502/504/400 的边界移动）;
   - 并发/共享状态变化（Store、Upstream 客户端复用）；
   - 静态资源引用完整性（index.html 引用的文件必须存在）；
   - 文档与实现脱节。
4. **输出变更简报**（写入回复 + 追加到 `runs/<id>.json` 的 change-analysis 段）：
   - 变更文件数、按目录分组的一行摘要；
   - 风险清单（高/中/低）；
   - 建议的评审重点（供 code-review 阶段复用）。

## 边界

- 只分析，不修复。修复建议留给 code-review / failure-triage。
- 不修改任何文件。
