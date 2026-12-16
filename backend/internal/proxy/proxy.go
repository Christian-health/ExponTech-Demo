// Package proxy 实现对上游服务（Prometheus / Alertmanager）的转发。
//
// 设计要点（对应平台健壮性要求）：
//   - 所有出站请求带超时，超时与不可达分别归为可识别的错误类型；
//   - 错误一律用 %w 包装，保留上游上下文，便于排障；
//   - 响应体大小受限，避免异常上游拖垮内存。
package proxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

const (
	// DefaultMaxBodyBytes 限制单次上游响应体读取上限（32MB）。
	DefaultMaxBodyBytes = 32 << 20
)

// ErrUpstreamTimeout 上游响应超时（含上游不可达导致的连接超时）。
var ErrUpstreamTimeout = errors.New("upstream timeout")

// ErrUpstreamUnreachable 上游连接失败（拒绝连接、DNS 解析失败等）。
var ErrUpstreamUnreachable = errors.New("upstream unreachable")

// Upstream 表示一个上游 HTTP 服务。
type Upstream struct {
	baseURL      *url.URL
	client       *http.Client
	maxRespBytes int64
}

// NewUpstream 创建上游客户端。timeout 同时约束连接与整次请求（含读响应体）。
func NewUpstream(baseURL string, timeout time.Duration) (*Upstream, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("parse upstream base url %q: %w", baseURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("upstream base url %q: scheme must be http/https", baseURL)
	}
	return &Upstream{
		baseURL:      u,
		client:       &http.Client{Timeout: timeout},
		maxRespBytes: DefaultMaxBodyBytes,
	}, nil
}

// Response 是上游返回的原始结果。
type Response struct {
	StatusCode int
	Body       []byte
}

// BaseURL 返回上游基地址（用于日志与状态展示）。
func (u *Upstream) BaseURL() string {
	return u.baseURL.String()
}

// Forward 将请求转发到上游的 path（带可选 query 与 body），返回原始状态码与响应体。
//
// 上游返回的任何状态码（包括 5xx）都不是本函数的 error——那属于上游的"正常应答"，
// 由调用方决定如何透传；error 仅代表"本次请求根本没能得到应答"。
func (u *Upstream) Forward(ctx context.Context, method, path string, query url.Values, body []byte) (*Response, error) {
	dst := *u.baseURL
	dst.Path = singleJoin(u.baseURL.Path, path)
	if len(query) > 0 {
		dst.RawQuery = query.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, method, dst.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request for %s %s: %w", method, dst.String(), err)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := u.client.Do(req)
	if err != nil {
		return nil, classifyUpstreamError(method, dst.String(), err)
	}
	defer func() {
		// 必须读完并关闭，否则连接无法复用；LimitReader 防御异常上游。
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, u.maxRespBytes+1))
		_ = resp.Body.Close()
	}()

	data, err := io.ReadAll(io.LimitReader(resp.Body, u.maxRespBytes))
	if err != nil {
		return nil, fmt.Errorf("read upstream %s %s response: %w", method, dst.String(), err)
	}
	return &Response{StatusCode: resp.StatusCode, Body: data}, nil
}

func classifyUpstreamError(method, target string, err error) error {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("%s %s: %w", method, target, ErrUpstreamTimeout)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s %s: %w", method, target, ErrUpstreamTimeout)
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Errorf("%s %s: %w: %w", method, target, ErrUpstreamUnreachable, urlErr.Err)
	}
	return fmt.Errorf("%s %s: %w: %w", method, target, ErrUpstreamUnreachable, err)
}

// singleJoin 拼接 base path 与子 path，避免出现双斜杠或丢失斜杠。
func singleJoin(base, sub string) string {
	if base == "" {
		return sub
	}
	if sub == "" {
		return base
	}
	last := base[len(base)-1] == '/'
	first := sub[0] == '/'
	switch {
	case last && first:
		return base + sub[1:]
	case !last && !first:
		return base + "/" + sub
	default:
		return base + sub
	}
}
