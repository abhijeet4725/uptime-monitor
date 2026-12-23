package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"uptime-monitor/internal/models"
	"uptime-monitor/internal/repository"
)

const (
	MinIntervalSeconds = 30
	DefaultChecksLimit = 50
	MaxChecksLimit     = 500
)

// ErrNotFound re-exports the repository sentinel so handlers only depend on service.
var ErrNotFound = repository.ErrNotFound

// ValidationError reports invalid user input so callers can map it to HTTP 400.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

// CreateMonitorInput contains the fields required to create a monitor.
type CreateMonitorInput struct {
	Name            string
	URL             string
	IntervalSeconds int
}

// MonitorService implements business rules for managing monitors and reading checks.
type MonitorService struct {
	monitors repository.MonitorRepository
	checks   repository.CheckRepository
	now      func() time.Time
}

// NewMonitorService constructs a MonitorService with the given repositories.
func NewMonitorService(monitors repository.MonitorRepository, checks repository.CheckRepository) *MonitorService {
	return &MonitorService{
		monitors: monitors,
		checks:   checks,
		now:      time.Now,
	}
}

// CreateMonitor validates input and persists a new active monitor.
func (s *MonitorService) CreateMonitor(ctx context.Context, input CreateMonitorInput) (models.Monitor, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return models.Monitor{}, &ValidationError{Message: "name is required"}
	}

	rawURL := strings.TrimSpace(input.URL)
	if err := validateMonitorURL(rawURL); err != nil {
		return models.Monitor{}, err
	}

	if input.IntervalSeconds < MinIntervalSeconds {
		return models.Monitor{}, &ValidationError{
			Message: fmt.Sprintf("interval_seconds must be at least %d", MinIntervalSeconds),
		}
	}

	monitor := models.Monitor{
		Name:            name,
		URL:             rawURL,
		IntervalSeconds: input.IntervalSeconds,
		IsActive:        true,
	}
	return s.monitors.Create(ctx, monitor)
}

// ListMonitors returns all monitors paired with their latest check result.
func (s *MonitorService) ListMonitors(ctx context.Context) ([]models.MonitorWithStatus, error) {
	return s.monitors.ListWithLatestCheck(ctx)
}

// GetMonitorDetail returns monitor details along with uptime percentage over the last 24 hours.
func (s *MonitorService) GetMonitorDetail(ctx context.Context, id int64) (models.MonitorDetail, error) {
	if id <= 0 {
		return models.MonitorDetail{}, &ValidationError{Message: "monitor id must be a positive integer"}
	}

	monitor, err := s.monitors.GetByID(ctx, id)
	if err != nil {
		return models.MonitorDetail{}, err
	}

	since := s.now().UTC().Add(-24 * time.Hour)
	stats, err := s.checks.GetUptimeStats(ctx, id, since)
	if err != nil {
		return models.MonitorDetail{}, err
	}

	detail := models.MonitorDetail{
		Monitor:     monitor,
		TotalChecks: stats.TotalChecks,
		UpChecks:    stats.UpChecks,
	}
	if stats.TotalChecks > 0 {
		pct := (float64(stats.UpChecks) / float64(stats.TotalChecks)) * 100
		detail.Uptime24h = &pct
	}
	return detail, nil
}

// ListChecks returns recent checks for a monitor, returning ErrNotFound if the monitor does not exist.
func (s *MonitorService) ListChecks(ctx context.Context, monitorID int64, limit int) ([]models.Check, error) {
	if monitorID <= 0 {
		return nil, &ValidationError{Message: "monitor id must be a positive integer"}
	}
	if limit < 0 {
		return nil, &ValidationError{Message: "limit must be a positive integer"}
	}
	if limit == 0 {
		limit = DefaultChecksLimit
	}
	if limit > MaxChecksLimit {
		limit = MaxChecksLimit
	}

	if _, err := s.monitors.GetByID(ctx, monitorID); err != nil {
		return nil, err
	}
	return s.checks.ListByMonitor(ctx, monitorID, limit)
}

// DeleteMonitor removes a monitor and its associated checks.
func (s *MonitorService) DeleteMonitor(ctx context.Context, id int64) error {
	if id <= 0 {
		return &ValidationError{Message: "monitor id must be a positive integer"}
	}
	return s.monitors.Delete(ctx, id)
}

func validateMonitorURL(raw string) error {
	if raw == "" {
		return &ValidationError{Message: "url is required"}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return &ValidationError{Message: "url is invalid"}
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return &ValidationError{Message: "url scheme must be http or https"}
	}
	if u.Host == "" || u.Hostname() == "" {
		return &ValidationError{Message: "url must include a host"}
	}
	return nil
}
