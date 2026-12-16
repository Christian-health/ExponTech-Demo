package webhook

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func samplePayload(fp, status string) Payload {
	return Payload{
		Version:  "4",
		Status:   "firing",
		Receiver: "web.hook",
		GroupAlerts: []Alert{{
			Status:      status,
			Labels:      map[string]string{"alertname": "NodeMemoryUsedOver10MB", "instance": "127.0.0.1:9100", "severity": "warning"},
			Annotations: map[string]string{"summary": "节点内存占用超过10MB"},
			Fingerprint: fp,
		}},
	}
}

func TestStore_PushAndList(t *testing.T) {
	s := NewStore(10)
	if n := s.Push(samplePayload("fp1", "firing")); n != 1 {
		t.Fatalf("accepted = %d, want 1", n)
	}
	events := s.List(10)
	if len(events) != 1 {
		t.Fatalf("len(events) = %d, want 1", len(events))
	}
	e := events[0]
	if e.Alertname != "NodeMemoryUsedOver10MB" || e.Severity != "warning" || e.Status != "firing" {
		t.Errorf("event = %+v", e)
	}
	if e.Summary != "节点内存占用超过10MB" {
		t.Errorf("summary = %q", e.Summary)
	}
}

func TestStore_DedupSameFingerprintStatus(t *testing.T) {
	s := NewStore(10)
	s.Push(samplePayload("fp1", "firing"))
	s.Push(samplePayload("fp1", "firing"))
	s.Push(samplePayload("fp1", "firing"))

	if s.Len() != 1 {
		t.Fatalf("dedup failed: len = %d, want 1", s.Len())
	}
	if got := s.List(10)[0].Deliveries; got != 3 {
		t.Errorf("deliveries = %d, want 3", got)
	}
}

func TestStore_StatusChangeCreatesNewEvent(t *testing.T) {
	s := NewStore(10)
	s.Push(samplePayload("fp1", "firing"))
	s.Push(samplePayload("fp1", "resolved"))

	if s.Len() != 2 {
		t.Fatalf("len = %d, want 2 (firing + resolved)", s.Len())
	}
	if newest := s.List(10)[0].Status; newest != "resolved" {
		t.Errorf("newest = %q, want resolved", newest)
	}
}

func TestStore_EvictsOldest(t *testing.T) {
	s := NewStore(2)
	s.Push(samplePayload("fp1", "firing"))
	s.Push(samplePayload("fp2", "firing"))
	s.Push(samplePayload("fp3", "firing"))

	if s.Len() != 2 {
		t.Fatalf("len = %d, want 2", s.Len())
	}
	for _, e := range s.List(10) {
		if e.Fingerprint == "fp1" {
			t.Errorf("oldest event fp1 should have been evicted")
		}
	}
}

func TestStore_FallbackKeyWithoutFingerprint(t *testing.T) {
	s := NewStore(10)
	p := samplePayload("", "firing") // fingerprint 为空 → 用 alertname/instance 兜底
	s.Push(p)
	s.Push(p)
	if s.Len() != 1 {
		t.Fatalf("fallback dedup failed: len = %d, want 1", s.Len())
	}
}

func TestHandler(t *testing.T) {
	s := NewStore(10)
	h := Handler(s)

	t.Run("valid", func(t *testing.T) {
		body, _ := json.Marshal(samplePayload("fp9", "firing"))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("code = %d, body = %s", rec.Code, rec.Body.String())
		}
		var resp struct {
			Status   string `json:"status"`
			Accepted int    `json:"accepted"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("bad json: %v", err)
		}
		if resp.Status != "ok" || resp.Accepted != 1 {
			t.Errorf("resp = %+v", resp)
		}
	})

	t.Run("invalid-json", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{not-json")))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("code = %d, want 400", rec.Code)
		}
	})

	t.Run("method-not-allowed", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("code = %d, want 405", rec.Code)
		}
	})
}
