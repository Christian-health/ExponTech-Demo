package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"extech/backend/internal/proxy"
	"extech/backend/internal/webhook"
)

// testEnv 组装一套可控依赖：可指定 Prom/AM 的上游实现（httptest server 或已关闭端口）。
type testEnv struct {
	mux      *http.ServeMux
	promUp   *proxy.Upstream
	amUp     *proxy.Upstream
	events   *webhook.Store
	features []Feature
}

func mustUp(t *testing.T, raw string) *proxy.Upstream {
	t.Helper()
	u, err := proxy.NewUpstream(raw, time.Second)
	if err != nil {
		t.Fatalf("NewUpstream(%q): %v", raw, err)
	}
	return u
}

func newTestEnv(t *testing.T, promURL, amURL string) *testEnv {
	t.Helper()
	env := &testEnv{
		promUp:   mustUp(t, promURL),
		amUp:     mustUp(t, amURL),
		events:   webhook.NewStore(10),
		features: DefaultFeatures(),
	}
	env.mux = NewRouter(Deps{
		Prom:         env.promUp,
		AM:           env.amUp,
		NodeExporter: "127.0.0.1:1", // 测试中固定不可达
		Events:       env.events,
		Features:     env.features,
		ProbeTimeout: 500 * time.Millisecond,
	})
	return env
}

func doReq(t *testing.T, mux *http.ServeMux, method, target string, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestMetricsQuery_MissingParam(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:9090", "http://127.0.0.1:9093")
	rec := doReq(t, env.mux, http.MethodGet, "/api/v1/metrics/query", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400", rec.Code)
	}
}

func TestMetricsQuery_Passthrough(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","data":{"result":[]}}`))
	}))
	defer up.Close()

	env := newTestEnv(t, up.URL, "http://127.0.0.1:9093")
	rec := doReq(t, env.mux, http.MethodGet, "/api/v1/metrics/query?query=up", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"success"`) {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestMetricsRange_MissingParam(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:9090", "http://127.0.0.1:9093")
	rec := doReq(t, env.mux, http.MethodGet, "/api/v1/metrics/range?query=up&start=0", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 (end/step missing)", rec.Code)
	}
}

func TestAlerts_UpstreamUnreachableIs502(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:9090", "http://127.0.0.1:1")
	rec := doReq(t, env.mux, http.MethodGet, "/api/v1/alerts", "")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("code = %d, want 502", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["code"] != "UPSTREAM_UNREACHABLE" {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestAlerts_UpstreamTimeoutIs504(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer slow.Close()

	env := &testEnv{}
	// 上游客户端超时 50ms，小于上游休眠时间，稳定触发超时。
	up, err := proxy.NewUpstream(slow.URL, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("NewUpstream: %v", err)
	}
	env.mux = NewRouter(Deps{
		Prom:         up,
		AM:           up,
		NodeExporter: "127.0.0.1:1",
		Events:       webhook.NewStore(10),
		Features:     DefaultFeatures(),
		ProbeTimeout: 500 * time.Millisecond,
	})
	rec := doReq(t, env.mux, http.MethodGet, "/api/v1/alerts", "")
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("code = %d, want 504", rec.Code)
	}
}

func TestCreateSilence_EmptyBody(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:9090", "http://127.0.0.1:9093")
	rec := doReq(t, env.mux, http.MethodPost, "/api/v1/alerts/silences", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400", rec.Code)
	}
}

func TestCreateSilence_Passthrough(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v2/silences" {
			t.Errorf("upstream got %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"silenceId":"abc"}`))
	}))
	defer up.Close()

	env := newTestEnv(t, "http://127.0.0.1:9090", up.URL)
	rec := doReq(t, env.mux, http.MethodPost, "/api/v1/alerts/silences", `{"matchers":[]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "abc") {
		t.Fatalf("code = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestFeatureAction_Planned(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:9090", "http://127.0.0.1:9093")
	rec := doReq(t, env.mux, http.MethodPost, "/api/v1/features/users/actions", "")
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("code = %d, want 501", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["code"] != "NOT_IMPLEMENTED" {
		t.Errorf("body = %s", rec.Body.String())
	}
	if !strings.Contains(body["message"], "开发中") {
		t.Errorf("message should mention 开发中: %q", body["message"])
	}
}

func TestFeatureAction_Unknown(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:9090", "http://127.0.0.1:9093")
	rec := doReq(t, env.mux, http.MethodPost, "/api/v1/features/nope/actions", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404", rec.Code)
	}
}

func TestStatus_AllDown(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:1", "http://127.0.0.1:2")
	rec := doReq(t, env.mux, http.MethodGet, "/api/v1/status", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d, want 503", rec.Code)
	}
	var body struct {
		OK         bool `json:"ok"`
		Components map[string]struct {
			OK bool `json:"ok"`
		} `json:"components"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if body.OK {
		t.Error("ok should be false")
	}
	for name, c := range body.Components {
		if c.OK {
			t.Errorf("component %s should be down", name)
		}
	}
}

func TestStatus_AllUp(t *testing.T) {
	prom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/-/ready") {
			t.Errorf("probe path = %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer prom.Close()
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer am.Close()

	// 一个真实可连的 TCP 监听，代表 node_exporter 端口。
	nodeLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer nodeLis.Close()

	env := newTestEnv(t, prom.URL, am.URL)
	env.mux = NewRouter(Deps{
		Prom:         env.promUp,
		AM:           env.amUp,
		NodeExporter: nodeLis.Addr().String(),
		Events:       env.events,
		Features:     env.features,
		ProbeTimeout: 500 * time.Millisecond,
	})
	rec := doReq(t, env.mux, http.MethodGet, "/api/v1/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || !body.OK {
		t.Errorf("ok = %v, err = %v", body.OK, err)
	}
}

func TestEvents(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:9090", "http://127.0.0.1:9093")
	env.events.Push(webhook.Payload{
		GroupAlerts: []webhook.Alert{{
			Status:      "firing",
			Labels:      map[string]string{"alertname": "X", "instance": "i", "severity": "critical"},
			Fingerprint: "fp",
		}},
	})
	rec := doReq(t, env.mux, http.MethodGet, "/api/v1/events?limit=10", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	var body struct {
		Total int `json:"total"`
		Items []struct {
			Alertname string `json:"alertname"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if body.Total != 1 || len(body.Items) != 1 || body.Items[0].Alertname != "X" {
		t.Errorf("body = %+v", body)
	}
}

func TestEvents_InvalidLimit(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:9090", "http://127.0.0.1:9093")
	rec := doReq(t, env.mux, http.MethodGet, "/api/v1/events?limit=abc", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400", rec.Code)
	}
}

func TestUnknownAPIPath(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:9090", "http://127.0.0.1:9093")
	rec := doReq(t, env.mux, http.MethodGet, "/api/v1/unknown", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "unknown api path") {
		t.Errorf("body = %s", rec.Body.String())
	}
}
