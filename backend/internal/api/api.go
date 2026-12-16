// Package api 实现平台 BFF 的路由与 handlers。
//
// 职责边界：
//   - 指标查询与告警管理：透传 Prometheus / Alertmanager 的应答（含其错误 JSON）；
//   - 平台自身语义（status / features / events）：本地组装应答；
//   - 上游不可达 / 超时统一映射为 502 / 504。
package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"extech/backend/internal/httputil"
	"extech/backend/internal/proxy"
	"extech/backend/internal/webhook"
)

// MaxBodyBytes 平台自身接口接受的请求体上限（1MB）。
const MaxBodyBytes = 1 << 20

// Feature 描述一个平台模块；未实现模块按占位语义应答。
type Feature struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Implemented bool   `json:"implemented"`
}

// Deps 是 API 层的依赖集合。
type Deps struct {
	Prom         *proxy.Upstream
	AM           *proxy.Upstream
	NodeExporter string // host:port，仅用于状态探测
	Events       *webhook.Store
	Features     []Feature
	ProbeTimeout time.Duration
}

// DefaultFeatures 平台模块清单：指标与告警已实现，其余为占位入口。
func DefaultFeatures() []Feature {
	return []Feature{
		{Name: "metrics", Description: "性能指标", Implemented: true},
		{Name: "alerts", Description: "告警管理", Implemented: true},
		{Name: "users", Description: "用户与权限", Implemented: false},
		{Name: "config", Description: "配置管理", Implemented: false},
		{Name: "tasks", Description: "任务编排", Implemented: false},
		{Name: "deploy", Description: "部署升级", Implemented: false},
	}
}

// NewRouter 创建仅含 API 路由的 ServeMux（静态资源由 main 挂载）。
func NewRouter(d Deps) *http.ServeMux {
	h := &handlers{deps: d}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/metrics/query", h.metricsQuery)
	mux.HandleFunc("GET /api/v1/metrics/range", h.metricsRange)
	mux.HandleFunc("GET /api/v1/alerts", h.alerts)
	mux.HandleFunc("POST /api/v1/alerts/silences", h.createSilence)
	mux.HandleFunc("GET /api/v1/events", h.events)
	mux.HandleFunc("GET /api/v1/status", h.status)
	mux.HandleFunc("GET /api/v1/features", h.listFeatures)
	mux.HandleFunc("POST /api/v1/features/{name}/actions", h.featureAction)

	// 未匹配到的 API 路径统一返回 JSON 404，避免落到静态文件服务。
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		httputil.Error(w, http.StatusNotFound, "NOT_FOUND", "unknown api path: "+r.URL.Path)
	})
	return mux
}

type handlers struct {
	deps Deps
}

// ---- 指标：透传 Prometheus ----

func (h *handlers) metricsQuery(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("query")
	if q == "" {
		httputil.Error(w, http.StatusBadRequest, "MISSING_PARAM", "query parameter \"query\" is required")
		return
	}
	h.forward(w, r, h.deps.Prom, http.MethodGet, "/api/v1/query", url.Values{"query": {q}}, nil)
}

func (h *handlers) metricsRange(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := q.Get("query")
	if query == "" {
		httputil.Error(w, http.StatusBadRequest, "MISSING_PARAM", "query parameter \"query\" is required")
		return
	}
	for _, k := range []string{"start", "end", "step"} {
		if q.Get(k) == "" {
			httputil.Error(w, http.StatusBadRequest, "MISSING_PARAM", "query parameter \""+k+"\" is required")
			return
		}
	}
	out := url.Values{
		"query": {query},
		"start": {q.Get("start")},
		"end":   {q.Get("end")},
		"step":  {q.Get("step")},
	}
	h.forward(w, r, h.deps.Prom, http.MethodGet, "/api/v1/query_range", out, nil)
}

// ---- 告警：透传 Alertmanager ----

func (h *handlers) alerts(w http.ResponseWriter, r *http.Request) {
	h.forward(w, r, h.deps.AM, http.MethodGet, "/api/v2/alerts", r.URL.Query(), nil)
}

func (h *handlers) createSilence(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxBodyBytes+1))
	if err != nil {
		httputil.Error(w, http.StatusBadRequest, "BAD_REQUEST", "read body: "+err.Error())
		return
	}
	if int64(len(body)) > MaxBodyBytes {
		httputil.Error(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request body exceeds 1MB")
		return
	}
	if len(body) == 0 {
		httputil.Error(w, http.StatusBadRequest, "EMPTY_BODY", "silence payload is required")
		return
	}
	h.forward(w, r, h.deps.AM, http.MethodPost, "/api/v2/silences", nil, body)
}

// ---- 平台自身 ----

func (h *handlers) events(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			httputil.Error(w, http.StatusBadRequest, "INVALID_PARAM", "limit must be a positive integer")
			return
		}
		limit = min(n, 500)
	}
	httputil.JSON(w, http.StatusOK, map[string]any{
		"total": h.deps.Events.Len(),
		"items": h.deps.Events.List(limit),
	})
}

func (h *handlers) listFeatures(w http.ResponseWriter, _ *http.Request) {
	httputil.JSON(w, http.StatusOK, map[string]any{"features": h.deps.Features})
}

func (h *handlers) featureAction(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	for _, f := range h.deps.Features {
		if f.Name != name {
			continue
		}
		if f.Implemented {
			httputil.Error(w, http.StatusNotAcceptable, "NO_GENERIC_ACTION",
				"feature \""+name+"\" is implemented; use its dedicated APIs instead")
			return
		}
		// 占位模块的统一语义：功能仍在开发中。
		httputil.Error(w, http.StatusNotImplemented, "NOT_IMPLEMENTED",
			"功能 ["+f.Description+"] 还在开发中")
		return
	}
	httputil.Error(w, http.StatusNotFound, "NOT_FOUND", "unknown feature: "+name)
}

// status 聚合三个依赖组件的连通性。
// 组件异常时整体以 503 表达，便于外部探活直接复用 HTTP 语义。
func (h *handlers) status(w http.ResponseWriter, r *http.Request) {
	type comp struct {
		OK        bool   `json:"ok"`
		Endpoint  string `json:"endpoint"`
		LatencyMs int64  `json:"latencyMs"`
		Error     string `json:"error,omitempty"`
	}

	timeout := h.deps.ProbeTimeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}

	promOK, promMs, promErr := probeReady(r.Context(), h.deps.Prom, timeout)
	amOK, amMs, amErr := probeReady(r.Context(), h.deps.AM, timeout)
	nodeOK, nodeMs, nodeErr := probeTCP(h.deps.NodeExporter, timeout)

	components := map[string]comp{
		"prometheus":   {OK: promOK, Endpoint: h.deps.Prom.BaseURL(), LatencyMs: promMs, Error: promErr},
		"alertmanager": {OK: amOK, Endpoint: h.deps.AM.BaseURL(), LatencyMs: amMs, Error: amErr},
		"nodeExporter": {OK: nodeOK, Endpoint: h.deps.NodeExporter, LatencyMs: nodeMs, Error: nodeErr},
	}
	allOK := promOK && amOK && nodeOK

	status := http.StatusOK
	if !allOK {
		status = http.StatusServiceUnavailable
	}
	httputil.JSON(w, status, map[string]any{
		"ok":         allOK,
		"checkedAt":  time.Now().UTC(),
		"components": components,
	})
}

// probeReady 通过上游的 /-/ready 探针判断可用性。
func probeReady(ctx context.Context, u *proxy.Upstream, timeout time.Duration) (ok bool, latencyMs int64, errMsg string) {
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	resp, err := u.Forward(pctx, http.MethodGet, "/-/ready", nil, nil)
	latencyMs = time.Since(start).Milliseconds()
	if err != nil {
		return false, latencyMs, err.Error()
	}
	return resp.StatusCode == http.StatusOK, latencyMs, ""
}

// probeTCP 对 host:port 做 TCP 连通性探测（node_exporter 无 ready 探针）。
func probeTCP(addr string, timeout time.Duration) (ok bool, latencyMs int64, errMsg string) {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, timeout)
	latencyMs = time.Since(start).Milliseconds()
	if err != nil {
		return false, latencyMs, err.Error()
	}
	_ = conn.Close()
	return true, latencyMs, ""
}

// ---- 上游转发与网络层错误映射 ----

func (h *handlers) forward(w http.ResponseWriter, r *http.Request, u *proxy.Upstream, method, path string, query url.Values, body []byte) {
	resp, err := u.Forward(r.Context(), method, path, query, body)
	if err != nil {
		slog.ErrorContext(r.Context(), "upstream request failed",
			slog.String("method", method),
			slog.String("path", path),
			slog.String("remote", r.RemoteAddr),
			slog.Any("err", err))
		switch {
		case errors.Is(err, proxy.ErrUpstreamTimeout):
			httputil.Error(w, http.StatusGatewayTimeout, "UPSTREAM_TIMEOUT", err.Error())
		default:
			httputil.Error(w, http.StatusBadGateway, "UPSTREAM_UNREACHABLE", err.Error())
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(resp.Body)
}
