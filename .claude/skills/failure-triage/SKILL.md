---
name: failure-triage
description: 失败排障：当工作流任一阶段（构建/单测/冒烟/环境预检/指标评估）失败时，定位根因并给出最小修复建议。当用户要求"排障 / 排查失败 / triage"时使用。
---

# 失败排障（failure-triage）

输入是"哪个阶段 + 什么输出"，输出是"根因分类 + 证据 + 最小修复建议"。
不做大面积修改——排障先于修复。

## 步骤

1. **固定输入**：记录失败阶段名与原始输出（构建器报错 / 测试失败 diff /
   冒烟 FAIL 行 / env-facts.json 失败组件 / metrics-eval.json 的 reason）。
2. **按阶段定位**（按证据层级递进，不跳步）：
   - **build 失败**：读编译错误 → 定位文件与语义（本仓库曾发生过 ServeMux
     注册冲突导致启动 panic 的事故，路由改动要回看 backend/cmd/bff/main.go mountStatic 注释）；
   - **test 失败**：读失败断言 → 复跑单个用例 `go test ./internal/<pkg> -run <name> -count=1 -v`；
   - **smoke 失败**：先跑 `./scripts/env-facts.sh` 区分"环境问题 vs 代码问题"：
     组件不通 → 环境问题（启动 run.sh / 检查上游）；组件全通仍 FAIL → 代码问题，
     结合 bff.log（runs/bff.log）里对应请求的状态码与耗时定位 handler；
   - **metrics-eval 失败**：读 runs/metrics-eval.json 的 reason——
     无样本（target 未抓取 / 表达式无匹配）还是样本过期（抓取中断），
     直接查 Prometheus `up{job="node_exporter"}` 与 targets 页面佐证。
3. **归类结论**：环境问题 / 代码缺陷 / 数据问题 / 脚本自身缺陷（断言口径错误）。
4. **最小修复建议**：给出能验证的最小改动（file:line + 改法 + 如何复验），
   经用户确认后再执行修复；修复后必须重跑失败阶段直至通过。
5. **留痕**：根因、证据、修复动作追加到 `runs/<id>.json` 的 failure-triage 段。

## 边界

- 不跳过失败阶段（没有"先放行"），不放宽断言来让脚本变绿。
- 修复属于代码变更，落地后回到失败阶段重新走完整链路。
