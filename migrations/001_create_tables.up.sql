CREATE TABLE IF NOT EXISTS monitors (
    id               BIGSERIAL PRIMARY KEY,
    name             TEXT NOT NULL,
    url              TEXT NOT NULL,
    interval_seconds INTEGER NOT NULL CHECK (interval_seconds >= 30),
    is_active        BOOLEAN NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS checks (
    id               BIGSERIAL PRIMARY KEY,
    monitor_id       BIGINT NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    checked_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    is_up            BOOLEAN NOT NULL,
    status_code      INTEGER,
    response_time_ms BIGINT NOT NULL,
    error            TEXT
);

CREATE INDEX IF NOT EXISTS idx_checks_monitor_checked_at
    ON checks (monitor_id, checked_at DESC);

-- Supports efficient retention cleanup deletes without scanning the whole table.
CREATE INDEX IF NOT EXISTS idx_checks_checked_at
    ON checks (checked_at);
