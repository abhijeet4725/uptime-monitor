package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"uptime-monitor/internal/models"
)

// PostgresMonitorRepository implements MonitorRepository backed by PostgreSQL.
type PostgresMonitorRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresMonitorRepository returns a monitor repository using the given pool.
func NewPostgresMonitorRepository(pool *pgxpool.Pool) *PostgresMonitorRepository {
	return &PostgresMonitorRepository{pool: pool}
}

func (r *PostgresMonitorRepository) Create(ctx context.Context, m models.Monitor) (models.Monitor, error) {
	const query = `
		INSERT INTO monitors (name, url, interval_seconds, is_active)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, url, interval_seconds, is_active, created_at`

	var created models.Monitor
	err := r.pool.QueryRow(ctx, query, m.Name, m.URL, m.IntervalSeconds, m.IsActive).Scan(
		&created.ID,
		&created.Name,
		&created.URL,
		&created.IntervalSeconds,
		&created.IsActive,
		&created.CreatedAt,
	)
	if err != nil {
		return models.Monitor{}, fmt.Errorf("insert monitor: %w", err)
	}
	return created, nil
}

func (r *PostgresMonitorRepository) ListWithLatestCheck(ctx context.Context) ([]models.MonitorWithStatus, error) {
	// LATERAL join uses idx_checks_monitor_checked_at to fetch only the newest check per monitor.
	const query = `
		SELECT
			m.id, m.name, m.url, m.interval_seconds, m.is_active, m.created_at,
			c.id, c.checked_at, c.is_up, c.status_code, c.response_time_ms, c.error
		FROM monitors m
		LEFT JOIN LATERAL (
			SELECT id, checked_at, is_up, status_code, response_time_ms, error
			FROM checks
			WHERE monitor_id = m.id
			ORDER BY checked_at DESC
			LIMIT 1
		) c ON TRUE
		ORDER BY m.id ASC`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list monitors with latest check: %w", err)
	}
	defer rows.Close()

	results := make([]models.MonitorWithStatus, 0)
	for rows.Next() {
		var item models.MonitorWithStatus
		var checkID *int64
		var checkedAt *time.Time
		var isUp *bool
		var statusCode *int
		var responseTimeMs *int64
		var checkErr *string

		if err := rows.Scan(
			&item.ID,
			&item.Name,
			&item.URL,
			&item.IntervalSeconds,
			&item.IsActive,
			&item.CreatedAt,
			&checkID,
			&checkedAt,
			&isUp,
			&statusCode,
			&responseTimeMs,
			&checkErr,
		); err != nil {
			return nil, fmt.Errorf("scan monitor with latest check: %w", err)
		}

		if checkID != nil && checkedAt != nil && isUp != nil && responseTimeMs != nil {
			item.LatestCheck = &models.Check{
				ID:             *checkID,
				MonitorID:      item.ID,
				CheckedAt:      *checkedAt,
				IsUp:           *isUp,
				StatusCode:     statusCode,
				ResponseTimeMs: *responseTimeMs,
				Error:          checkErr,
			}
		}

		results = append(results, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate monitors with latest check: %w", err)
	}
	return results, nil
}

func (r *PostgresMonitorRepository) ListActive(ctx context.Context) ([]models.Monitor, error) {
	const query = `
		SELECT id, name, url, interval_seconds, is_active, created_at
		FROM monitors
		WHERE is_active = TRUE
		ORDER BY id ASC`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list active monitors: %w", err)
	}
	defer rows.Close()

	monitors := make([]models.Monitor, 0)
	for rows.Next() {
		var m models.Monitor
		if err := rows.Scan(&m.ID, &m.Name, &m.URL, &m.IntervalSeconds, &m.IsActive, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan active monitor: %w", err)
		}
		monitors = append(monitors, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active monitors: %w", err)
	}
	return monitors, nil
}

func (r *PostgresMonitorRepository) GetByID(ctx context.Context, id int64) (models.Monitor, error) {
	const query = `
		SELECT id, name, url, interval_seconds, is_active, created_at
		FROM monitors
		WHERE id = $1`

	var m models.Monitor
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&m.ID,
		&m.Name,
		&m.URL,
		&m.IntervalSeconds,
		&m.IsActive,
		&m.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.Monitor{}, ErrNotFound
		}
		return models.Monitor{}, fmt.Errorf("get monitor by id: %w", err)
	}
	return m, nil
}

func (r *PostgresMonitorRepository) Delete(ctx context.Context, id int64) error {
	const query = `DELETE FROM monitors WHERE id = $1`

	tag, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("delete monitor: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// PostgresCheckRepository implements CheckRepository backed by PostgreSQL.
type PostgresCheckRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresCheckRepository returns a check repository using the given pool.
func NewPostgresCheckRepository(pool *pgxpool.Pool) *PostgresCheckRepository {
	return &PostgresCheckRepository{pool: pool}
}

func (r *PostgresCheckRepository) Create(ctx context.Context, c models.Check) (models.Check, error) {
	const query = `
		INSERT INTO checks (monitor_id, checked_at, is_up, status_code, response_time_ms, error)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, monitor_id, checked_at, is_up, status_code, response_time_ms, error`

	var created models.Check
	err := r.pool.QueryRow(
		ctx,
		query,
		c.MonitorID,
		c.CheckedAt,
		c.IsUp,
		c.StatusCode,
		c.ResponseTimeMs,
		c.Error,
	).Scan(
		&created.ID,
		&created.MonitorID,
		&created.CheckedAt,
		&created.IsUp,
		&created.StatusCode,
		&created.ResponseTimeMs,
		&created.Error,
	)
	if err != nil {
		return models.Check{}, fmt.Errorf("insert check: %w", err)
	}
	return created, nil
}

func (r *PostgresCheckRepository) ListByMonitor(ctx context.Context, monitorID int64, limit int) ([]models.Check, error) {
	const query = `
		SELECT id, monitor_id, checked_at, is_up, status_code, response_time_ms, error
		FROM checks
		WHERE monitor_id = $1
		ORDER BY checked_at DESC
		LIMIT $2`

	rows, err := r.pool.Query(ctx, query, monitorID, limit)
	if err != nil {
		return nil, fmt.Errorf("list checks by monitor: %w", err)
	}
	defer rows.Close()

	checks := make([]models.Check, 0)
	for rows.Next() {
		var c models.Check
		if err := rows.Scan(
			&c.ID,
			&c.MonitorID,
			&c.CheckedAt,
			&c.IsUp,
			&c.StatusCode,
			&c.ResponseTimeMs,
			&c.Error,
		); err != nil {
			return nil, fmt.Errorf("scan check: %w", err)
		}
		checks = append(checks, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate checks: %w", err)
	}
	return checks, nil
}

func (r *PostgresCheckRepository) GetUptimeStats(ctx context.Context, monitorID int64, since time.Time) (models.UptimeStats, error) {
	const query = `
		SELECT
			COUNT(*)::BIGINT,
			COALESCE(COUNT(*) FILTER (WHERE is_up), 0)::BIGINT
		FROM checks
		WHERE monitor_id = $1 AND checked_at >= $2`

	var stats models.UptimeStats
	if err := r.pool.QueryRow(ctx, query, monitorID, since).Scan(&stats.TotalChecks, &stats.UpChecks); err != nil {
		return models.UptimeStats{}, fmt.Errorf("get uptime stats: %w", err)
	}
	return stats, nil
}

func (r *PostgresCheckRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	const query = `DELETE FROM checks WHERE checked_at < $1`

	tag, err := r.pool.Exec(ctx, query, cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete expired checks: %w", err)
	}
	return tag.RowsAffected(), nil
}
