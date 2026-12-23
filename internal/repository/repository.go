package repository

import (
	"context"
	"errors"
	"time"

	"uptime-monitor/internal/models"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("record not found")

// MonitorRepository defines persistence operations for monitors.
type MonitorRepository interface {
	Create(ctx context.Context, m models.Monitor) (models.Monitor, error)
	ListWithLatestCheck(ctx context.Context) ([]models.MonitorWithStatus, error)
	ListActive(ctx context.Context) ([]models.Monitor, error)
	GetByID(ctx context.Context, id int64) (models.Monitor, error)
	Delete(ctx context.Context, id int64) error
}

// CheckRepository defines persistence operations for check results.
type CheckRepository interface {
	Create(ctx context.Context, c models.Check) (models.Check, error)
	ListByMonitor(ctx context.Context, monitorID int64, limit int) ([]models.Check, error)
	GetUptimeStats(ctx context.Context, monitorID int64, since time.Time) (models.UptimeStats, error)
	DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}
