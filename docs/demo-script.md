# 演示剧本（约 15 分钟）

目标岗位：存储管理平台与 AI 研发工程方向。
两条主线：① 存储运维平台（告警 + 指标，真实链路）② AI 研发工作流（Skills + delivery）。

## 0. 开场（1 min）

- 一句话定位："这是一个能跑的存储运维平台 demo：Go BFF 转发 Prometheus/Alertmanager，
  前端看真实主机指标与活跃告警；同时它自带一套 AI 研发工作流，用 Agent Skills 把
  变更分析到发布预检的链路固化下来。"
- 指出真实数据源：本机的 node_exporter（8s 抓取）→ Prometheus → Alertmanager。

## 1. 平台主线（5 min）

1. `./scripts/run.sh` 启动（讲幂等：重复执行直接跳过）。
2. 浏览器打开 <http://127.0.0.1:8080>：
   - **顶栏状态台账**：三个组件在线状态 + 实时延迟（来自 /api/v1/status 探测）；
   - **性能指标**：CPU / 内存 / 磁盘 I/O / 网络 / 根分区，30 分钟曲线（真实 PromQL）；
   - **告警管理**：活跃告警表（AM 透传）+ 平台事件表（webhook 落库）。
3. 讲告警双通道：列表走 AM API，事件走 webhook 落库（fingerprint 去重、投递计数）。
4. 演示静默：任一告警点"静默 2h"→ AM 创建静默 → 状态变化。
5. 制造一个事件（讲 webhook 闭环）：
   ```bash
   curl -X POST -H 'Content-Type: application/json' -d '{"version":"4","status":"firing",
     "receiver":"web.hook","alerts":[{"status":"firing","labels":{"alertname":"DemoHighLatency",
     "instance":"127.0.0.1:9100","severity":"warning"},"annotations":{"summary":"演示：注入一条告警"}}]}' \
     http://127.0.0.1:5001/
   ```
   刷新页面，事件表出现该条目（deliveries=1）；重复 POST 同 payload，看到 deliveries 递增——
   即 Store 的去重合并语义。
6. 占位模块：点"用户与权限"→ toast"功能 [xx] 还在开发中"——
   说明平台模块化边界：未实现模块也有统一 API 语义（501 + 文案）。

## 2. 健壮性讲述（2 min，结合代码）

- 上游错误二分：超时 504 / 不可达 502（proxy.go 的分类与 %w 包装）；
- 边界防护：请求体 1MB 限额、响应体 32MB LimitReader、status 探测 2s 超时；
- 真实事故复盘：`GET /` 与 `/api/` 在同一 ServeMux 注册冲突导致启动 panic，
  单测没抓住、冒烟第一轮就抓住——引出"工作流的冒烟层"（见 design.md 事故记录）。

## 3. AI 工作流主线（5 min）

1. 展示 `.claude/skills/` 五个 Skill 与 `scripts/` 确定性脚本层的分工
   （脚本出事实、Skill 出判断，见 docs/skill-guide.md）。
2. 现场跑确定性脚本：
   ```bash
   ./scripts/env-facts.sh      # 四组件连通性 → runs/env-facts.json
   ./scripts/metrics-eval.sh   # 五面板指标新鲜度 → runs/metrics-eval.json
   ```
3. 在 Claude Code 里执行 `/delivery`：完整走
   变更分析 → 代码评审 → 构建/单测 → 冒烟 → 环境预检 → 发布预检（**人工确认 gate**）→ 评估报告。
   - 强调 gate：agent 只呈报事实，发布与否由人决定；
   - 强调失败路径：任一阶段失败自动进 failure-triage，修复后从失败阶段重跑；
   - 展示 `runs/<id>.json` 的阶段矩阵与 `runs/report-<id>.md`。

## 4. 收尾（2 min）

- 工程习惯对照：错误映射统一、边界输入有断言、日志带上下文、文档与实现互锁（api.md ↔ smoke.sh）；
- 可能的追问与答案见下表。

## 常见追问

| 追问 | 答点 |
|---|---|
| 为什么 BFF 透传而不是自己聚合？ | 保持上游口径不漂移；平台语义（status/features/events）才本地组装 |
| webhook 事件是内存态，重启就丢？ | 是，demo 明确取舍；生产化落点：事件落库/追加日志 + 去重键持久化 |
| ServeMux 冲突怎么发现的？ | 冒烟第一轮启动 panic；已复盘进 design.md 与 code-review skill 的检查清单 |
| 图表颜色为什么固定三色？ | 系列色按槽位固定分配并通过色觉障碍（CVD）校验，不随结果数量循环 |
| AI 工作流里 agent 会不会乱来？ | 事实层全部来自确定性脚本；skill 写明边界；唯一决策点留给人工 gate |
