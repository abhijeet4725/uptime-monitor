package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"uptime-monitor/internal/models"
	"uptime-monitor/internal/repository"
	"uptime-monitor/internal/service"
)

type stubMonitorRepo struct {
	mu       sync.Mutex
	nextID   int64
	monitors map[int64]models.Monitor
}

func newStubMonitorRepo() *stubMonitorRepo {
	return &stubMonitorRepo{nextID: 1, monitors: make(map[int64]models.Monitor)}
}

func (r *stubMonitorRepo) Create(_ context.Context, m models.Monitor) (models.Monitor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m.ID = r.nextID
	r.nextID++
	m.CreatedAt = time.Now().UTC()
	r.monitors[m.ID] = m
	return m, nil
}

func (r *stubMonitorRepo) ListWithLatestCheck(_ context.Context) ([]models.MonitorWithStatus, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]models.MonitorWithStatus, 0, len(r.monitors))
	for _, m := range r.monitors {
		out = append(out, models.MonitorWithStatus{Monitor: m})
	}
	return out, nil
}

func (r *stubMonitorRepo) ListActive(_ context.Context) ([]models.Monitor, error) {
	return nil, nil
}

func (r *stubMonitorRepo) GetByID(_ context.Context, id int64) (models.Monitor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.monitors[id]
	if !ok {
		return models.Monitor{}, repository.ErrNotFound
	}
	return m, nil
}

func (r *stubMonitorRepo) Delete(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.monitors[id]; !ok {
		return repository.ErrNotFound
	}
	delete(r.monitors, id)
	return nil
}

type stubCheckRepo struct {
	checks []models.Check
}

func (r *stubCheckRepo) Create(_ context.Context, c models.Check) (models.Check, error) {
	r.checks = append(r.checks, c)
	return c, nil
}

func (r *stubCheckRepo) ListByMonitor(_ context.Context, monitorID int64, limit int) ([]models.Check, error) {
	out := make([]models.Check, 0)
	for i := len(r.checks) - 1; i >= 0 && len(out) < limit; i-- {
		if r.checks[i].MonitorID == monitorID {
			out = append(out, r.checks[i])
		}
	}
	return out, nil
}

func (r *stubCheckRepo) GetUptimeStats(_ context.Context, monitorID int64, since time.Time) (models.UptimeStats, error) {
	var stats models.UptimeStats
	for _, c := range r.checks {
		if c.MonitorID != monitorID || c.CheckedAt.Before(since) {
			continue
		}
		stats.TotalChecks++
		if c.IsUp {
			stats.UpChecks++
		}
	}
	return stats, nil
}

func (r *stubCheckRepo) DeleteOlderThan(_ context.Context, _ time.Time) (int64, error) {
	return 0, nil
}

func newTestHandler(pingErr error) (http.Handler, *stubCheckRepo) {
	mRepo := newStubMonitorRepo()
	cRepo := &stubCheckRepo{}
	svc := service.NewMonitorService(mRepo, cRepo)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := New(svc, func(context.Context) error { return pingErr }, logger, "test-instance", "1.0.0-test")
	return h.Routes(), cRepo
}

func TestHandlerHealthAndRoot(t *testing.T) {
	t.Run("health ok", func(t *testing.T) {
		router, _ := newTestHandler(nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["status"] != "ok" {
			t.Fatalf("body = %v, want status=ok", body)
		}
	})

	t.Run("health db down returns 503", func(t *testing.T) {
		router, _ := newTestHandler(errors.New("connection refused"))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
		assertErrorJSON(t, rec.Body.Bytes())
	})

	t.Run("root returns instance id and version", func(t *testing.T) {
		router, _ := newTestHandler(nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["instance_id"] != "test-instance" || body["version"] != "1.0.0-test" {
			t.Fatalf("unexpected root body: %v", body)
		}
	})
}

func TestHandlerMonitorLifecycle(t *testing.T) {
	router, cRepo := newTestHandler(nil)

	// Initial list returns empty JSON array.
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/monitors", nil))
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /monitors status = %d, want 200", listRec.Code)
	}
	var initial []models.MonitorWithStatus
	if err := json.Unmarshal(listRec.Body.Bytes(), &initial); err != nil || len(initial) != 0 {
		t.Fatalf("expected empty list, got %s (err=%v)", listRec.Body.String(), err)
	}

	// Create monitor.
	createBody := `{"name":"Example","url":"https://example.com","interval_seconds":60}`
	createRec := httptest.NewRecorder()
	router.ServeHTTP(createRec, httptest.NewRequest(http.MethodPost, "/monitors", bytes.NewBufferString(createBody)))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /monitors status = %d, want 201 (body=%s)", createRec.Code, createRec.Body.String())
	}
	var created models.Monitor
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}

	// Seed two checks (1 up, 1 down => 50% uptime).
	cRepo.checks = append(cRepo.checks,
		models.Check{ID: 1, MonitorID: created.ID, CheckedAt: time.Now().UTC().Add(-2 * time.Minute), IsUp: true},
		models.Check{ID: 2, MonitorID: created.ID, CheckedAt: time.Now().UTC().Add(-1 * time.Minute), IsUp: false},
	)

	// GET /monitors/{id}
	idStr := strconv.FormatInt(created.ID, 10)
	detailRec := httptest.NewRecorder()
	router.ServeHTTP(detailRec, httptest.NewRequest(http.MethodGet, "/monitors/"+idStr, nil))
	if detailRec.Code != http.StatusOK {
		t.Fatalf("GET /monitors/{id} status = %d, want 200", detailRec.Code)
	}
	var detail models.MonitorDetail
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detail.Uptime24h == nil || *detail.Uptime24h != 50 {
		t.Fatalf("uptime_24h = %v, want 50", detail.Uptime24h)
	}

	// GET /monitors/{id}/checks?limit=1
	checksRec := httptest.NewRecorder()
	router.ServeHTTP(checksRec, httptest.NewRequest(http.MethodGet, "/monitors/"+idStr+"/checks?limit=1", nil))
	if checksRec.Code != http.StatusOK {
		t.Fatalf("GET /monitors/{id}/checks status = %d, want 200", checksRec.Code)
	}
	var checks []models.Check
	if err := json.Unmarshal(checksRec.Body.Bytes(), &checks); err != nil {
		t.Fatalf("decode checks: %v", err)
	}
	if len(checks) != 1 || checks[0].ID != 2 {
		t.Fatalf("expected newest check only, got %+v", checks)
	}

	// DELETE /monitors/{id}
	delRec := httptest.NewRecorder()
	router.ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, "/monitors/"+idStr, nil))
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /monitors/{id} status = %d, want 204", delRec.Code)
	}

	// Subsequent GET returns 404.
	missingRec := httptest.NewRecorder()
	router.ServeHTTP(missingRec, httptest.NewRequest(http.MethodGet, "/monitors/"+idStr, nil))
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("GET deleted monitor status = %d, want 404", missingRec.Code)
	}
	assertErrorJSON(t, missingRec.Body.Bytes())
}

func TestHandlerErrors(t *testing.T) {
	router, _ := newTestHandler(nil)

	tests := []struct {
		name       string
		method     string
		target     string
		body       string
		wantStatus int
	}{
		{"invalid JSON", http.MethodPost, "/monitors", `{bad`, http.StatusBadRequest},
		{"unknown JSON field", http.MethodPost, "/monitors", `{"name":"A","url":"https://example.com","interval_seconds":60,"extra":1}`, http.StatusBadRequest},
		{"trailing JSON", http.MethodPost, "/monitors", `{"name":"A","url":"https://example.com","interval_seconds":60}{}`, http.StatusBadRequest},
		{"interval below 30", http.MethodPost, "/monitors", `{"name":"A","url":"https://example.com","interval_seconds":10}`, http.StatusBadRequest},
		{"ftp url", http.MethodPost, "/monitors", `{"name":"A","url":"ftp://example.com","interval_seconds":60}`, http.StatusBadRequest},
		{"invalid monitor id on get", http.MethodGet, "/monitors/abc", "", http.StatusBadRequest},
		{"negative monitor id on get", http.MethodGet, "/monitors/-1", "", http.StatusBadRequest},
		{"not found monitor", http.MethodGet, "/monitors/999", "", http.StatusNotFound},
		{"invalid limit", http.MethodGet, "/monitors/1/checks?limit=abc", "", http.StatusBadRequest},
		{"zero limit", http.MethodGet, "/monitors/1/checks?limit=0", "", http.StatusBadRequest},
		{"checks not found", http.MethodGet, "/monitors/999/checks", "", http.StatusNotFound},
		{"delete invalid id", http.MethodDelete, "/monitors/abc", "", http.StatusBadRequest},
		{"delete not found", http.MethodDelete, "/monitors/999", "", http.StatusNotFound},
		{"unknown route returns JSON 404", http.MethodGet, "/nope", "", http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader
			if tc.body != "" {
				body = bytes.NewBufferString(tc.body)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, body))

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			assertErrorJSON(t, rec.Body.Bytes())
		})
	}
}

func TestRecoverMiddleware(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := RecoverMiddleware(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	assertErrorJSON(t, rec.Body.Bytes())
}

func assertErrorJSON(t *testing.T, raw []byte) {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("expected JSON error body, got %q: %v", string(raw), err)
	}
	if body["error"] == "" {
		t.Fatalf("expected non-empty error field in %v", body)
	}
}
