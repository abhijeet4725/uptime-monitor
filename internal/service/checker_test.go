package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"uptime-monitor/internal/models"
)

func TestCheckerCheckURL(t *testing.T) {
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upSrv.Close()

	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, upSrv.URL, http.StatusFound)
	}))
	defer redirectSrv.Close()

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()

	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(500 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	defer slowSrv.Close()

	checker := NewChecker(nil, nil, nil, CheckerConfig{
		Timeout:  120 * time.Millisecond,
		PoolSize: 2,
	}, withAllowPrivateIPs(true))

	tests := []struct {
		name           string
		url            string
		wantUp         bool
		wantStatus     *int
		wantErrContain string
	}{
		{
			name:       "200 OK is up",
			url:        upSrv.URL,
			wantUp:     true,
			wantStatus: intPtr(http.StatusOK),
		},
		{
			name:       "302 redirect to 200 is up",
			url:        redirectSrv.URL,
			wantUp:     true,
			wantStatus: intPtr(http.StatusOK),
		},
		{
			name:           "500 is down",
			url:            errSrv.URL,
			wantUp:         false,
			wantStatus:     intPtr(http.StatusInternalServerError),
			wantErrContain: "500",
		},
		{
			name:           "slow server times out as down",
			url:            slowSrv.URL,
			wantUp:         false,
			wantStatus:     nil,
			wantErrContain: "timeout",
		},
		{
			name:           "unsupported scheme is down",
			url:            "ftp://example.com",
			wantUp:         false,
			wantStatus:     nil,
			wantErrContain: "unsupported url scheme",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := checker.CheckURL(context.Background(), tc.url)
			if res.IsUp != tc.wantUp {
				t.Fatalf("IsUp = %v, want %v (err=%q)", res.IsUp, tc.wantUp, derefString(res.Error))
			}
			if tc.wantStatus == nil {
				if res.StatusCode != nil {
					t.Fatalf("StatusCode = %d, want nil", *res.StatusCode)
				}
			} else {
				if res.StatusCode == nil || *res.StatusCode != *tc.wantStatus {
					t.Fatalf("StatusCode = %v, want %d", res.StatusCode, *tc.wantStatus)
				}
			}
			if tc.wantErrContain != "" {
				if res.Error == nil || !strings.Contains(strings.ToLower(*res.Error), strings.ToLower(tc.wantErrContain)) {
					t.Fatalf("Error = %q, want substring %q", derefString(res.Error), tc.wantErrContain)
				}
			} else if res.Error != nil {
				t.Fatalf("unexpected Error = %q", *res.Error)
			}
		})
	}
}

func TestCheckerRunWorkerAndRetentionCleanup(t *testing.T) {
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upSrv.Close()

	downSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer downSrv.Close()

	checks := newFakeCheckRepo()
	monitors := newFakeMonitorRepo(checks)

	m1, _ := monitors.Create(context.Background(), models.Monitor{Name: "Up", URL: upSrv.URL, IntervalSeconds: 60, IsActive: true})
	m2, _ := monitors.Create(context.Background(), models.Monitor{Name: "Down", URL: downSrv.URL, IntervalSeconds: 60, IsActive: true})

	// Seed one expired check (40 days old) and one recent check.
	_, _ = checks.Create(context.Background(), models.Check{
		MonitorID: m1.ID,
		CheckedAt: time.Now().UTC().AddDate(0, 0, -40),
		IsUp:      true,
	})
	_, _ = checks.Create(context.Background(), models.Check{
		MonitorID: m2.ID,
		CheckedAt: time.Now().UTC().Add(-1 * time.Hour),
		IsUp:      true,
	})

	checker := NewChecker(monitors, checks, nil, CheckerConfig{
		Timeout:       2 * time.Second,
		PoolSize:      2,
		RetentionDays: 30,
		PollInterval:  20 * time.Millisecond,
		CleanupEvery:  50 * time.Millisecond,
	}, withAllowPrivateIPs(true))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		checker.Run(ctx)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		checks.mu.Lock()
		total := len(checks.checks)
		cleanups := checks.deleteCalls
		checks.mu.Unlock()
		// Expected: 1 recent seeded check + 2 new checks = 3 total (old check deleted).
		if total >= 3 && cleanups >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("checker did not stop promptly after context cancellation")
	}

	checks.mu.Lock()
	defer checks.mu.Unlock()
	if checks.deleteCalls == 0 {
		t.Fatal("expected retention cleanup to run at least once")
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -30)
	for _, c := range checks.checks {
		if c.CheckedAt.Before(cutoff) {
			t.Fatalf("found expired check that should have been deleted: %+v", c)
		}
	}
	if len(checks.checks) != 3 {
		t.Fatalf("expected 3 remaining checks (1 seeded recent + 2 fresh), got %d", len(checks.checks))
	}
}

func intPtr(v int) *int {
	return &v
}
