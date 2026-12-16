# ExponTech 存储运维管理平台 Demo

对标"存储管理平台与AI研发工程方向"岗位的面试演示项目，包含两条主线：

1. **存储运维管理平台（告警 + 性能指标）**：Go 后端（BFF）转发请求到 Prometheus / Alertmanager，
   前端展示真实主机指标曲线与活跃告警；其余平台特性（用户与权限、配置管理、任务编排、部署升级）为占位入口。
2. **AI 研发工作流**：`.claude/skills/` 下 5 个 Agent Skills + `delivery` 工作流命令 + `scripts/` 确定性脚本，
   覆盖 变更分析 → 代码评审 → 构建/单测 → 环境预检 → 发布预检（人工确认）→ 失败排障 → 交付评估 全链路。

## 环境依赖（已就绪，运行于本机）

| 组件 | 地址 | 说明 |
|---|---|---|
| Prometheus | http://127.0.0.1:9090 | 抓取 node_exporter（8s），评估告警规则（15s） |
| Alertmanager | http://127.0.0.1:9093 | webhook 指向 `127.0.0.1:5001`（本平台 BFF 接收） |
| node_exporter | http://127.0.0.1:9100 | 真实主机指标来源 |

## 快速开始

```bash
./scripts/run.sh      # 构建并启动 BFF（:8080 平台 + :5001 告警 webhook）
./scripts/stop.sh     # 停止
./scripts/smoke.sh    # API 冒烟验证
```

浏览器访问 <http://127.0.0.1:8080> ：左侧导航「性能指标 / 告警管理」为真实功能，
「用户与权限 / 配置管理 / 任务编排 / 部署升级」点击后提示功能开发中。

## 目录结构

```
backend/    Go BFF：/api/v1/* 转发 Prometheus、Alertmanager；:5001 接收 AM webhook 告警事件
web/static/ 单页前端（原生 HTML/JS + ECharts vendored）
scripts/    启停脚本 + AI 工作流的确定性脚本层（build/test/smoke/env-facts/metrics-eval）
.claude/    Agent Skills（5 个）+ delivery 工作流命令
runs/       工作流执行状态文件与评估报告（gitignore）
docs/       设计、接口、Skill 开发指南、演示剧本、JD 对照
```

## AI 工作流使用

在 Claude Code 中执行 `/delivery`，按阶段运行：
变更分析 → 代码评审 → 构建/单测 → 冒烟 → 环境预检 → 发布预检（人工确认）→ 评估报告。
任一阶段失败自动进入 `failure-triage` 排障，状态与耗时记录于 `runs/<id>.json`。

详见 [docs/skill-guide.md](docs/skill-guide.md) 与 [docs/demo-script.md](docs/demo-script.md)。
