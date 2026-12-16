# JD 对照：本 demo 覆盖了什么

目标岗位方向：**存储管理平台与 AI 研发工程**。
本文件把 demo 的实现点映射到该方向的核心能力项（按能力项组织，未附具体 JD 原文；
对照实际 JD 时按行增删即可）。

## 存储管理平台侧

| 能力项 | demo 证据 | 位置 |
|---|---|---|
| 监控体系接入（指标采集/查询） | BFF 透传 PromQL 即时/范围查询；node_exporter 8s 抓取 | backend/internal/proxy、api/metricsQuery|Range |
| 告警链路（接收/去重/展示/处置） | AM webhook 事件落库（fingerprint+status 去重、Deliveries 计数）+ AM v2 透传 + 2h 静默 | backend/internal/webhook、api/alerts/Silences |
| 平台化思维（模块边界） | features 清单：已实现/占位统一语义（501 + 文案），前端占位入口 | api.DefaultFeatures、featureAction |
| 服务健壮性 | 超时/不可达错误二分（504/502）、请求体 1MB / 响应体 32MB 限额、panic 恢复、优雅退出 | proxy.go、main.go |
| 可观测自身 | 结构化访问日志（method/path/status/duration）、status 组件探测（含延迟） | main.go logRequest、api/status |
| 前端交付能力 | 原生 JS 单页：状态台账、五面板指标、告警/事件表、静默交互、toast | web/static |

## AI 研发工程侧

| 能力项 | demo 证据 | 位置 |
|---|---|---|
| Agent Skills 工程化 | 5 个 Skill：结构化 frontmatter、触发词路由、步骤/边界/留痕契约 | .claude/skills/ |
| 工作流编排 | delivery 阶段链 + runs/<id>.json 状态机 + 失败自动排障 + 续跑 | .claude/commands/delivery.md |
| 确定性脚本层（事实与判断分离） | build/test/smoke/env-facts/metrics-eval，脚本出事实、Skill 出判断 | scripts/ |
| 质量门禁与人工确认 | 发布预检五步串联 + 人工确认 gate（agent 不代做发布决定） | release-check skill |
| 失败闭环 | failure-triage：按阶段定位根因 → 最小修复 → 从失败阶段重跑 | failure-triage skill |
| 真实事故反哺流程 | ServeMux 注册冲突事故复盘进 design.md 与 code-review 清单 | docs/design.md |

## 差距与延伸（面试可主动讲）

- 平台侧占位模块（用户/配置/任务/部署）是边界演示，非实现；
- 事件存储为内存环形缓存，生产化方向是落库 + 去重键持久化；
- 无认证/多租户；无横向扩展考虑（BFF 无状态，可水平扩）；
- AI 工作流的"发布"在本 demo 中是交付确认，未接真实部署管道。
