# 接口文档

BFF 监听两个端口：`:8080`（平台 API + 静态页）、`:5001`（Alertmanager webhook）。
除转发接口外，应答均为 `{"code","message"}`（错误）或平台组装的 JSON。

## 指标（透传 Prometheus）

| 方法 | 路径 | 参数 | 说明 |
|---|---|---|---|
| GET | `/api/v1/metrics/query` | `query`（必填） | 即时查询，透传 Prom `/api/v1/query` 应答 |
| GET | `/api/v1/metrics/range` | `query`、`start`、`end`、`step`（均必填） | 范围查询，透传 Prom `/api/v1/query_range` 应答 |

缺必填参数 → `400 MISSING_PARAM`；上游超时 → `504 UPSTREAM_TIMEOUT`；不可达 → `502 UPSTREAM_UNREACHABLE`。

```bash
curl 'http://127.0.0.1:8080/api/v1/metrics/query?query=up'
curl 'http://127.0.0.1:8080/api/v1/metrics/range?query=node_load1&start=$(date -d "-10min" +%s)&end=$(date +%s)&step=15s'
```

## 告警（透传 Alertmanager v2）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/alerts` | 透传 AM `/api/v2/alerts`（query 原样转发） |
| POST | `/api/v1/alerts/silences` | 透传 AM `/api/v2/silences`，body 为 AM 静默对象 |

POST 约束：空 body → `400 EMPTY_BODY`；超 1MB → `413 PAYLOAD_TOO_LARGE`；
非 JSON（上游应答）原样透传。前端静默请求体：

```json
{"matchers":[{"name":"alertname","value":"X","isRegex":false},
             {"name":"instance","value":"h:9100","isRegex":false}],
 "startsAt":"2026-12-16T09:00:00Z","endsAt":"2026-12-16T11:00:00Z",
 "createdBy":"platform-demo","comment":"从存储运维管理平台发起的 2 小时静默"}
```

## 平台事件（webhook 落库）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/events` | `limit`（正整数，默认 50，上限 500）；应答 `{"total": n, "items": [Event...]}`，按接收时间倒序 |

Event 字段：`id`、`receivedAt`、`fingerprint`、`alertname`、`instance`、`severity`、
`status`（firing/resolved）、`summary`、`description`、`generatorURL`、`deliveries`。
同一 `fingerprint+status` 的重复投递合并为一条（`deliveries` 递增、`receivedAt` 刷新）。

## webhook 入口（:5001）

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/` | Alertmanager webhook 负载；应答 `{"status":"ok","accepted":n}` |

非 POST → `405 METHOD_NOT_ALLOWED`；非法 JSON → `400 INVALID_PAYLOAD`；
超 1MB → `413 PAYLOAD_TOO_LARGE`。Alertmanager 侧 `web.hook` receiver 指向 `127.0.0.1:5001`。

## 平台状态与元信息

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/status` | 探测三个组件（Prom/AM 走 `/-/ready`，node_exporter 走 TCP）；全通 `200 {"ok":true,...}`，任一异常 `503 {"ok":false,...}`；含各组件 endpoint 与 latencyMs |
| GET | `/api/v1/features` | 平台模块清单：metrics/alerts 已实现，users/config/tasks/deploy 占位 |
| POST | `/api/v1/features/{name}/actions` | 已实现模块 → `406 NO_GENERIC_ACTION`；占位模块 → `501 NOT_IMPLEMENTED`（message："功能 [xx] 还在开发中"）；未知 → `404` |

## 兜底

未匹配的 `/api/*` 路径返回 JSON `404 {"code":"NOT_FOUND"}`（不落静态文件服务）；
静态资源对非 API 路径由 FileServer 提供；未捕获 panic → `500 INTERNAL`（已恢复并记日志）。

## 冒烟覆盖

以上全部行为均有 `scripts/smoke.sh` 断言（17 项），发布预检以该脚本为准。
