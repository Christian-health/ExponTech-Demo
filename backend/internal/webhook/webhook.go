// Package webhook 接收 Alertmanager 的 webhook 告警通知（复用现有 alertmanager.yml 中
// web.hook receiver 的 127.0.0.1:5001 配置），解析为平台告警事件并去重暂存。
package webhook

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

// MaxPayloadBytes 单次 webhook 请求体上限（1MB），防御异常大包。
const MaxPayloadBytes = 1 << 20

// Alert 是 Alertmanager webhook 负载中的单个告警（仅取平台关心的字段）。
type Alert struct {
	Status       string            `json:"status"`
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	StartsAt     time.Time         `json:"startsAt,omitempty"`
	EndsAt       time.Time         `json:"endsAt,omitempty"`
	GeneratorURL string            `json:"generatorURL,omitempty"`
	Fingerprint  string            `json:"fingerprint,omitempty"`
}

// Payload 是 Alertmanager POST 到 webhook 的完整负载。
type Payload struct {
	Version     string  `json:"version"`
	GroupKey    string  `json:"groupKey"`
	Status      string  `json:"status"`
	Receiver    string  `json:"receiver"`
	GroupAlerts []Alert `json:"alerts"`
}

// Event 是平台视角的一条告警事件记录。
type Event struct {
	ID           int64     `json:"id"`
	ReceivedAt   time.Time `json:"receivedAt"`
	Fingerprint  string    `json:"fingerprint"`
	Alertname    string    `json:"alertname"`
	Instance     string    `json:"instance"`
	Severity     string    `json:"severity"`
	Status       string    `json:"status"`
	Summary      string    `json:"summary,omitempty"`
	Description  string    `json:"description,omitempty"`
	GeneratorURL string    `json:"generatorURL,omitempty"`
	Deliveries   int       `json:"deliveries"`
}

// Store 是线程安全的告警事件环形缓存。
// 同一 fingerprint+status 的重复投递合并为一条事件（Deliveries 递增、ReceivedAt 刷新）。
type Store struct {
	mu      sync.Mutex
	events  []*Event
	byKey   map[string]*Event
	cap     int
	nextSeq int64
}

// NewStore 创建容量为 capacity 的事件存储，超容量丢弃最旧事件。
func NewStore(capacity int) *Store {
	if capacity <= 0 {
		capacity = 1000
	}
	return &Store{
		events: make([]*Event, 0, capacity),
		byKey:  make(map[string]*Event, capacity),
		cap:    capacity,
	}
}

// Push 解析负载中的告警并入库，返回接受的事件条数。
// fingerprint 为空的告警以 alertname+instance+status 兜底做键。
func (s *Store) Push(p Payload) int {
	accepted := 0
	now := time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, a := range p.GroupAlerts {
		fp := a.Fingerprint
		if fp == "" {
			fp = a.Labels["alertname"] + "/" + a.Labels["instance"]
		}
		key := fp + "|" + a.Status

		if exist, ok := s.byKey[key]; ok {
			exist.ReceivedAt = now
			exist.Deliveries++
			if sum, ok := a.Annotations["summary"]; ok {
				exist.Summary = sum
			}
			accepted++
			continue
		}

		e := &Event{
			ID:           s.nextSeq,
			ReceivedAt:   now,
			Fingerprint:  fp,
			Alertname:    a.Labels["alertname"],
			Instance:     a.Labels["instance"],
			Severity:     a.Labels["severity"],
			Status:       a.Status,
			Summary:      a.Annotations["summary"],
			Description:  a.Annotations["description"],
			GeneratorURL: a.GeneratorURL,
			Deliveries:   1,
		}
		s.nextSeq++

		s.byKey[key] = e
		s.events = append(s.events, e)

		// 超容量：丢弃最旧的事件（切片头部），并清理其索引。
		if len(s.events) > s.cap {
			dropped := s.events[0]
			delete(s.byKey, dropped.Fingerprint+"|"+dropped.Status)
			s.events = s.events[1:]
		}
		accepted++
	}
	return accepted
}

// List 返回最新的事件副本（按接收时间倒序），最多 limit 条。
func (s *Store) List(limit int) []Event {
	if limit <= 0 {
		limit = 50
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]Event, 0, min(limit, len(s.events)))
	for i := len(s.events) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, *s.events[i])
	}
	return out
}

// Len 返回当前事件总数。
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.events)
}

// Handler 返回接收 Alertmanager webhook 的 http.Handler（挂载在 POST /）。
func Handler(store *Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "only POST is accepted")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, MaxPayloadBytes+1))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "read body: "+err.Error())
			return
		}
		if int64(len(body)) > MaxPayloadBytes {
			writeErr(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "payload exceeds 1MB")
			return
		}

		var p Payload
		if err := json.Unmarshal(body, &p); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_PAYLOAD", "invalid alertmanager webhook payload: "+err.Error())
			return
		}
		accepted := store.Push(p)
		writeJSON(w, http.StatusOK, map[string]any{
			"status":   "ok",
			"accepted": accepted,
		})
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"code": code, "message": msg})
}
