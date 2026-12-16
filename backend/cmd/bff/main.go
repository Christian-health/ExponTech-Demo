// bff 是存储运维管理平台的后端服务：
//
//   - :8080  承载前端静态页与 /api/v1/* 平台 API（转发 Prometheus / Alertmanager）；
//   - :5001  接收 Alertmanager 的 webhook 告警通知（复用现有 alertmanager.yml 配置）。
package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"extech/backend/internal/api"
	"extech/backend/internal/httputil"
	"extech/backend/internal/proxy"
	"extech/backend/internal/webhook"
)

type config struct {
	HTTPAddr        string
	WebhookAddr     string
	PromURL         string
	AMURL           string
	NodeExporter    string
	StaticDir       string
	UpstreamTimeout time.Duration
}

func loadConfig() config {
	return config{
		HTTPAddr:        getenv("BFF_HTTP_ADDR", ":8080"),
		WebhookAddr:     getenv("BFF_WEBHOOK_ADDR", ":5001"),
		PromURL:         getenv("BFF_PROM_URL", "http://127.0.0.1:9090"),
		AMURL:           getenv("BFF_AM_URL", "http://127.0.0.1:9093"),
		NodeExporter:    getenv("BFF_NODE_EXPORTER", "127.0.0.1:9100"),
		StaticDir:       getenv("BFF_STATIC_DIR", "./web/static"),
		UpstreamTimeout: getDuration("BFF_UPSTREAM_TIMEOUT", 10*time.Second),
	}
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getDuration(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		slog.Warn("invalid duration env, using default", "key", key, "value", v, "default", def)
	}
	return def
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	cfg := loadConfig()

	prom, err := proxy.NewUpstream(cfg.PromURL, cfg.UpstreamTimeout)
	if err != nil {
		slog.Error("init prometheus upstream", slog.Any("err", err))
		os.Exit(1)
	}
	am, err := proxy.NewUpstream(cfg.AMURL, cfg.UpstreamTimeout)
	if err != nil {
		slog.Error("init alertmanager upstream", slog.Any("err", err))
		os.Exit(1)
	}

	store := webhook.NewStore(1000)

	// ---- API + 静态资源 ----
	apiMux := api.NewRouter(api.Deps{
		Prom:         prom,
		AM:           am,
		NodeExporter: cfg.NodeExporter,
		Events:       store,
		Features:     api.DefaultFeatures(),
		ProbeTimeout: 2 * time.Second,
	})
	root, err := mountStatic(apiMux, cfg.StaticDir)
	if err != nil {
		slog.Warn("static dir unavailable, serving API only", slog.String("dir", cfg.StaticDir), slog.Any("err", err))
		root = apiMux
	}

	// ---- Alertmanager webhook ----
	whMux := http.NewServeMux()
	whMux.Handle("POST /", webhook.Handler(store))

	mainSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           withCommon(root),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	whSrv := &http.Server{
		Addr:              cfg.WebhookAddr,
		Handler:           withCommon(whMux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 2)
	go func() {
		slog.Info("bff listening", slog.String("addr", cfg.HTTPAddr),
			slog.String("prom", cfg.PromURL), slog.String("alertmanager", cfg.AMURL))
		errCh <- mainSrv.ListenAndServe()
	}()
	go func() {
		slog.Info("webhook listening", slog.String("addr", cfg.WebhookAddr))
		errCh <- whSrv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server failed", slog.Any("err", err))
			stop()
		}
	case <-ctx.Done():
		slog.Info("shutdown signal received")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = mainSrv.Shutdown(shutdownCtx)
	_ = whSrv.Shutdown(shutdownCtx)
	slog.Info("bff stopped")
}

// mountStatic 组合最终处理器：/api/* 交给 API 路由（含 JSON 404 兜底），
// 其余路径交给静态文件服务（index.html 为平台首页）。
//
// 不在同一个 ServeMux 上注册 "GET /" 与 "/api/"：方法限定的根模式与方法通配的
// 前缀模式请求空间重叠，注册即 panic（net/http 优先级规则）；显式分流没有该问题。
func mountStatic(api http.Handler, dir string) (http.Handler, error) {
	fsys := os.DirFS(dir)
	if _, err := fs.Stat(fsys, "index.html"); err != nil {
		return nil, err
	}
	static := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		static.ServeHTTP(w, r)
	}), nil
}

// withCommon 组合请求日志与 panic 恢复中间件。
func withCommon(next http.Handler) http.Handler {
	return recoverPanic(logRequest(next))
}

// statusWriter 记录响应状态码，用于访问日志；未显式 WriteHeader 时视为 200。
type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (s *statusWriter) WriteHeader(code int) {
	if !s.wrote {
		s.status = code
		s.wrote = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(rw, r)
		slog.Info("http request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rw.status),
			slog.Int64("durationMs", time.Since(start).Milliseconds()),
			slog.String("remote", r.RemoteAddr),
		)
	})
}

func recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("panic recovered",
					slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("panic", rec))
				httputil.Error(w, http.StatusInternalServerError, "INTERNAL", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
