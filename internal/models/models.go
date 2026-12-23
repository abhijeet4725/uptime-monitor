package models

import "time"

// Monitor represents a configured URL check target.
type Monitor struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	URL             string    `json:"url"`
	IntervalSeconds int       `json:"interval_seconds"`
	IsActive        bool      `json:"is_active"`
	CreatedAt       time.Time `json:"created_at"`
}

// Check represents the outcome of a single HTTP probe against a monitor.
type Check struct {
	ID             int64     `json:"id"`
	MonitorID      int64     `json:"monitor_id"`
	CheckedAt      time.Time `json:"checked_at"`
	IsUp           bool      `json:"is_up"`
	StatusCode     *int      `json:"status_code,omitempty"`
	ResponseTimeMs int64     `json:"response_time_ms"`
	Error          *string   `json:"error,omitempty"`
}

// MonitorWithStatus pairs a monitor with its most recent check, if any.
type MonitorWithStatus struct {
	Monitor
	LatestCheck *Check `json:"latest_check"`
}

// UptimeStats summarizes check results over a time window.
type UptimeStats struct {
	TotalChecks int64
	UpChecks    int64
}

// MonitorDetail extends a monitor with 24-hour uptime metrics.
type MonitorDetail struct {
	Monitor
	// Uptime24h is nil when no checks were recorded in the last 24 hours.
	Uptime24h   *float64 `json:"uptime_24h"`
	TotalChecks int64    `json:"total_checks_24h"`
	UpChecks    int64    `json:"up_checks_24h"`
}
