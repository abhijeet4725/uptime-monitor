package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"uptime-monitor/internal/models"
	"uptime-monitor/internal/repository"
)

type fakeMonitorRepo struct {
	mu       sync.Mutex
	nextID   int64
	monitors map[int64]models.Monitor
	checks   *fakeCheckRepo
}

func newFakeMonitorRepo(checks *fakeCheckRepo) *fakeMonitorRepo {
	return &fakeMonitorRepo{
		nextID:   1,
		monitors: make(map[int64]models.Monitor),
		checks:   checks,
	}
}

func (r *fakeMonitorRepo) Create(_ context.Context, m models.Monitor) (models.Monitor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m.ID = r.nextID
	r.nextID++
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	r.monitors[m.ID] = m
	return m, nil
}

func (r *fakeMonitorRepo) ListWithLatestCheck(_ context.Context) ([]models.MonitorWithStatus, error) {
	r.mu.Lock()
	list := make([]models.Monitor, 0, len(r.monitors))
	for _, m := range r.monitors {
		list = append(list, m)
	}
	r.mu.Unlock()

	out := make([]models.MonitorWithStatus, 0, len(list))
	for _, m := range list {
		item := models.MonitorWithStatus{Monitor: m}
		if r.checks != nil {
			latest := r.checks.latestForMonitor(m.ID)
			item.LatestCheck = latest
		}
		out = append(out, item)
	}
	return out, nil
}

func (r *fakeMonitorRepo) ListActive(_ context.Context) ([]models.Monitor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]models.Monitor, 0, len(r.monitors))
	for _, m := range r.monitors {
		if m.IsActive {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *fakeMonitorRepo) GetByID(_ context.Context, id int64) (models.Monitor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.monitors[id]
	if !ok {
		return models.Monitor{}, repository.ErrNotFound
	}
	return m, nil
}

func (r *fakeMonitorRepo) Delete(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.monitors[id]; !ok {
		return repository.ErrNotFound
	}
	delete(r.monitors, id)
	return nil
}

type fakeCheckRepo struct {
	mu          sync.Mutex
	nextID      int64
	checks      []models.Check
	lastLimit   int
	deleteCalls int
}

func newFakeCheckRepo() *fakeCheckRepo {
	return &fakeCheckRepo{nextID: 1}
}

func (r *fakeCheckRepo) Create(_ context.Context, c models.Check) (models.Check, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c.ID = r.nextID
	r.nextID++
	r.checks = append(r.checks, c)
	return c, nil
}

func (r *fakeCheckRepo) ListByMonitor(_ context.Context, monitorID int64, limit int) ([]models.Check, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastLimit = limit
	out := make([]models.Check, 0)
	for i := len(r.checks) - 1; i >= 0 && len(out) < limit; i-- {
		if r.checks[i].MonitorID == monitorID {
			out = append(out, r.checks[i])
		}
	}
	return out, nil
}

func (r *fakeCheckRepo) GetUptimeStats(_ context.Context, monitorID int64, since time.Time) (models.UptimeStats, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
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

func (r *fakeCheckRepo) DeleteOlderThan(_ context.Context, cutoff time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deleteCalls++
	kept := make([]models.Check, 0, len(r.checks))
	var deleted int64
	for _, c := range r.checks {
		if c.CheckedAt.Before(cutoff) {
			deleted++
			continue
		}
		kept = append(kept, c)
	}
	r.checks = kept
	return deleted, nil
}

func (r *fakeCheckRepo) latestForMonitor(monitorID int64) *models.Check {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.checks) - 1; i >= 0; i-- {
		if r.checks[i].MonitorID == monitorID {
			cp := r.checks[i]
			return &cp
		}
	}
	return nil
}

func TestMonitorServiceCreateMonitor(t *testing.T) {
	tests := []struct {
		name           string
		input          CreateMonitorInput
		wantErrContain string
	}{
		{
			name: "valid https monitor",
			input: CreateMonitorInput{
				Name:            "  Example API  ",
				URL:             "https://example.com/health",
				IntervalSeconds: 60,
			},
		},
		{
			name: "valid http monitor at minimum interval",
			input: CreateMonitorInput{
				Name:            "Minimum Interval",
				URL:             "http://example.com",
				IntervalSeconds: 30,
			},
		},
		{
			name: "empty name",
			input: CreateMonitorInput{
				Name:            "   ",
				URL:             "https://example.com",
				IntervalSeconds: 60,
			},
			wantErrContain: "name is required",
		},
		{
			name: "empty url",
			input: CreateMonitorInput{
				Name:            "No URL",
				URL:             "",
				IntervalSeconds: 60,
			},
			wantErrContain: "url is required",
		},
		{
			name: "non http scheme",
			input: CreateMonitorInput{
				Name:            "FTP",
				URL:             "ftp://example.com/file",
				IntervalSeconds: 60,
			},
			wantErrContain: "http or https",
		},
		{
			name: "missing host",
			input: CreateMonitorInput{
				Name:            "Missing Host",
				URL:             "https:///health",
				IntervalSeconds: 60,
			},
			wantErrContain: "host",
		},
		{
			name: "interval below minimum",
			input: CreateMonitorInput{
				Name:            "Too Fast",
				URL:             "https://example.com",
				IntervalSeconds: 29,
			},
			wantErrContain: "at least 30",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			checks := newFakeCheckRepo()
			monitors := newFakeMonitorRepo(checks)
			svc := NewMonitorService(monitors, checks)

			created, err := svc.CreateMonitor(context.Background(), tc.input)
			if tc.wantErrContain != "" {
				var vErr *ValidationError
				if !errors.As(err, &vErr) {
					t.Fatalf("expected ValidationError, got %T (%v)", err, err)
				}
				if !strings.Contains(vErr.Message, tc.wantErrContain) {
					t.Fatalf("error %q does not contain %q", vErr.Message, tc.wantErrContain)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if created.ID == 0 || !created.IsActive {
				t.Fatalf("unexpected created monitor: %+v", created)
			}
			if created.Name != strings.TrimSpace(tc.input.Name) {
				t.Fatalf("Name = %q, want trimmed %q", created.Name, strings.TrimSpace(tc.input.Name))
			}
		})
	}
}

func TestMonitorServiceGetMonitorDetailUptime(t *testing.T) {
	fixedNow := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name        string
		checks      []models.Check
		wantNil     bool
		wantPercent float64
		wantTotal   int64
		wantUp      int64
	}{
		{
			name:    "no checks returns nil uptime",
			checks:  nil,
			wantNil: true,
		},
		{
			name: "100 percent up",
			checks: []models.Check{
				{CheckedAt: fixedNow.Add(-1 * time.Hour), IsUp: true},
				{CheckedAt: fixedNow.Add(-2 * time.Hour), IsUp: true},
			},
			wantPercent: 100,
			wantTotal:   2,
			wantUp:      2,
		},
		{
			name: "partial uptime ignores checks older than 24h",
			checks: []models.Check{
				{CheckedAt: fixedNow.Add(-25 * time.Hour), IsUp: false}, // excluded
				{CheckedAt: fixedNow.Add(-3 * time.Hour), IsUp: true},
				{CheckedAt: fixedNow.Add(-2 * time.Hour), IsUp: true},
				{CheckedAt: fixedNow.Add(-1 * time.Hour), IsUp: true},
				{CheckedAt: fixedNow.Add(-30 * time.Minute), IsUp: false},
			},
			wantPercent: 75,
			wantTotal:   4,
			wantUp:      3,
		},
		{
			name: "0 percent up",
			checks: []models.Check{
				{CheckedAt: fixedNow.Add(-10 * time.Minute), IsUp: false},
			},
			wantPercent: 0,
			wantTotal:   1,
			wantUp:      0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			checks := newFakeCheckRepo()
			monitors := newFakeMonitorRepo(checks)
			svc := NewMonitorService(monitors, checks)
			svc.now = func() time.Time { return fixedNow }

			m, err := svc.CreateMonitor(context.Background(), CreateMonitorInput{
				Name:            "API",
				URL:             "https://example.com",
				IntervalSeconds: 60,
			})
			if err != nil {
				t.Fatalf("create monitor: %v", err)
			}
			for _, c := range tc.checks {
				c.MonitorID = m.ID
				_, _ = checks.Create(context.Background(), c)
			}

			detail, err := svc.GetMonitorDetail(context.Background(), m.ID)
			if err != nil {
				t.Fatalf("GetMonitorDetail error: %v", err)
			}
			if tc.wantNil {
				if detail.Uptime24h != nil {
					t.Fatalf("Uptime24h = %v, want nil", *detail.Uptime24h)
				}
				return
			}
			if detail.Uptime24h == nil {
				t.Fatalf("Uptime24h = nil, want %v", tc.wantPercent)
			}
			if *detail.Uptime24h != tc.wantPercent {
				t.Fatalf("Uptime24h = %v, want %v", *detail.Uptime24h, tc.wantPercent)
			}
			if detail.TotalChecks != tc.wantTotal || detail.UpChecks != tc.wantUp {
				t.Fatalf("counts = (%d, %d), want (%d, %d)", detail.TotalChecks, detail.UpChecks, tc.wantTotal, tc.wantUp)
			}
		})
	}
}

func TestMonitorServiceListChecksAndDelete(t *testing.T) {
	checks := newFakeCheckRepo()
	monitors := newFakeMonitorRepo(checks)
	svc := NewMonitorService(monitors, checks)
	ctx := context.Background()

	m, err := svc.CreateMonitor(ctx, CreateMonitorInput{
		Name:            "API",
		URL:             "https://example.com",
		IntervalSeconds: 60,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}

	if _, err := svc.ListChecks(ctx, m.ID, 0); err != nil {
		t.Fatalf("ListChecks default limit: %v", err)
	}
	if checks.lastLimit != DefaultChecksLimit {
		t.Fatalf("default limit = %d, want %d", checks.lastLimit, DefaultChecksLimit)
	}

	if _, err := svc.ListChecks(ctx, m.ID, 9999); err != nil {
		t.Fatalf("ListChecks capped limit: %v", err)
	}
	if checks.lastLimit != MaxChecksLimit {
		t.Fatalf("capped limit = %d, want %d", checks.lastLimit, MaxChecksLimit)
	}

	var vErr *ValidationError
	if _, err := svc.ListChecks(ctx, m.ID, -5); !errors.As(err, &vErr) {
		t.Fatalf("expected ValidationError for negative limit, got %v", err)
	}

	if _, err := svc.ListChecks(ctx, 999, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown monitor, got %v", err)
	}

	if err := svc.DeleteMonitor(ctx, m.ID); err != nil {
		t.Fatalf("DeleteMonitor: %v", err)
	}
	if err := svc.DeleteMonitor(ctx, m.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound deleting twice, got %v", err)
	}
	if _, err := svc.GetMonitorDetail(ctx, m.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
