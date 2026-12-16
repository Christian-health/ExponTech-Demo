package proxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestForward_Passthrough(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" {
			t.Errorf("path = %q, want /api/v1/query", r.URL.Path)
		}
		if got := r.URL.Query().Get("query"); got != "up" {
			t.Errorf("query = %q, want up", got)
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("missing Accept header")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"success"}`))
	}))
	defer up.Close()

	u, err := NewUpstream(up.URL, 2*time.Second)
	if err != nil {
		t.Fatalf("NewUpstream: %v", err)
	}
	resp, err := u.Forward(context.Background(), http.MethodGet, "/api/v1/query",
		url.Values{"query": {"up"}}, nil)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if string(resp.Body) != `{"status":"success"}` {
		t.Errorf("body = %q", string(resp.Body))
	}
}

func TestForward_TimeoutClassified(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()

	u, err := NewUpstream(up.URL, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("NewUpstream: %v", err)
	}
	_, err = u.Forward(context.Background(), http.MethodGet, "/-/ready", nil, nil)
	if !errors.Is(err, ErrUpstreamTimeout) {
		t.Fatalf("err = %v, want ErrUpstreamTimeout", err)
	}
}

func TestForward_UnreachableClassified(t *testing.T) {
	// 占用一个已关闭的端口，模拟连接拒绝。
	u, err := NewUpstream("http://127.0.0.1:1", 500*time.Millisecond)
	if err != nil {
		t.Fatalf("NewUpstream: %v", err)
	}
	_, err = u.Forward(context.Background(), http.MethodGet, "/api/v2/alerts", nil, nil)
	if !errors.Is(err, ErrUpstreamUnreachable) {
		t.Fatalf("err = %v, want ErrUpstreamUnreachable", err)
	}
}

func TestForward_UpstreamErrorStatusIsNotError(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"status":"error"}`, http.StatusInternalServerError)
	}))
	defer up.Close()

	u, _ := NewUpstream(up.URL, time.Second)
	resp, err := u.Forward(context.Background(), http.MethodGet, "/api/v1/query", nil, nil)
	if err != nil {
		t.Fatalf("upstream 5xx should not be a transport error: %v", err)
	}
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
}

func TestNewUpstream_RejectsBadURL(t *testing.T) {
	if _, err := NewUpstream("ftp://not-http", time.Second); err == nil {
		t.Fatal("want error for non-http scheme")
	}
}

func TestBaseURL(t *testing.T) {
	u, _ := NewUpstream("http://127.0.0.1:9090", time.Second)
	if got := u.BaseURL(); got != "http://127.0.0.1:9090" {
		t.Errorf("BaseURL = %q", got)
	}
}
