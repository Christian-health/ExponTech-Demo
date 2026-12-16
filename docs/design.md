# 架构设计

## 总体结构

```
浏览器 ──HTTP──▶ BFF :8080 ──转发──▶ Prometheus :9090（node_exporter 抓取 8s）
                  │   └──转发──▶ Alertmanager :9093
Alertmanager ──webhook──▶ BFF :5001（web.hook receiver）
```

- **BFF 是唯一入口**：前端只与本平台通信，Prometheus / Alertmanager 的查询与操作
  全部经 BFF 转发。上游地址、超时、静态目录由环境变量配置（见 `backend/cmd/bff/main.go` loadConfig）。
- **告警双通道**：实时列表走 AM API 透传；历史事件经 webhook 由平台自行落库
  （`webhook.Store` 环形缓存，fingerprint+status 去重、Deliveries 计数）。

## 关键设计决策

| 决策 | 理由 |
|---|---|
| 透传而非聚合改写 | 指标查询与告警列表保持上游原生应答（含其错误 JSON），BFF 不做二次建模，避免口径漂移 |
| 平台自身语义本地组装 | status / features / events 是平台概念，由 BFF 组装；组件探测聚合为整体 503，外部探活直接复用 HTTP 语义 |
| 上游错误二分 | 超时（`proxy.ErrUpstreamTimeout`）→ 504，不可达 → 502；上游 5xx 是"正常应答"原样透传（proxy.Forward 的 error 仅代表"没有得到应答"） |
| 响应体限额 | 上游 32MB / 平台接口与 webhook 1MB（LimitReader），防御异常上游拖垮内存 |
| 优雅退出 | signal.NotifyContext + Shutdown 双服务器，5s 排空 |
| webhook 事件环形缓存 | 内存态 demo，容量 1000，超容量丢最旧；同 fingerprint+status 重复合并为一次事件（Deliveries++） |

## 路由与静态资源

API 路由（`backend/internal/api/api.go`）与静态文件服务在 main 组合为根处理器：
`/api/*` 交给 API mux（含 JSON 404 兜底），其余交给 FileServer（index.html 为首页）。

> 事故记录：最初把 `GET /`（静态）与 `/api/`（方法通配兜底）注册进同一个 ServeMux，
> 两者请求空间重叠，**启动即 panic**（net/http 优先级规则："GET / matches fewer methods
> than /api/, but has a more general path pattern"）。修复：显式分流（mountStatic），
> 不再让两个模式竞争。单测覆盖不了组合注册，该类问题由 `scripts/smoke.sh` 把关。

## 目录

```
backend/cmd/bff/            入口：配置、双服务器、中间件（日志/panic 恢复）、静态组合
backend/internal/api/       路由与 handlers（透传 + 平台语义 + status 探测）
backend/internal/proxy/     上游转发（超时/不可达分类、响应体限额、连接复用）
backend/internal/webhook/   AM webhook 解析与事件环形缓存
backend/internal/httputil/  统一 JSON 应答与错误结构 {"code","message"}
web/static/                 单页前端（原生 JS + vendored ECharts；无构建步骤）
scripts/                    启停、冒烟、构建/单测、env-facts、metrics-eval（工作流数据层）
.claude/skills/             5 个 Agent Skills；.claude/commands/delivery.md 为工作流编排
```

## 错误应答约定

平台自身接口统一 `{"code": "<大写蛇形>", "message": "..."}`：
`MISSING_PARAM` / `EMPTY_BODY` / `PAYLOAD_TOO_LARGE` / `INVALID_PARAM` /
`NOT_FOUND` / `NOT_IMPLEMENTED`（占位模块 501，message 即前端 toast 文案）/
`UPSTREAM_TIMEOUT`(504) / `UPSTREAM_UNREACHABLE`(502) / `INTERNAL`(500)。

## 前端

单页（无框架）：顶栏组件状态（15s 轮询 /api/v1/status，带延迟读数）、
五个指标面板（/api/v1/metrics/range，30 分钟窗口 15s 步长）、
告警列表（透传 AM v2，支持 2h 静默）、事件列表（/api/v1/events）。
图表系列色固定顺序 `#338ced / #e76624 / #00a888`（通过 CVD 校验，不随结果数量循环）。
