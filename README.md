# Uptime Monitor

A stateless Go backend service that checks HTTP/HTTPS endpoints on a schedule, stores check history in PostgreSQL, and exposes a JSON REST API.

> **Security notice:** There is **no authentication or authorization yet**. Do not expose this API directly to the public internet without putting it behind an authenticated proxy/gateway or adding auth middleware first.

There is no alerting yet—just the REST API, background checker, and static web UI served at `/ui/`.

## Overview

The codebase is organized in layers with one-way dependencies (`handler → service → repository → models`).

```mermaid
flowchart LR
    Client["Client / Load Balancer"] --> Handler["internal/handler\n(HTTP routes + middleware)"]
    Handler --> Service["internal/service\n(MonitorService)"]
    Service --> Repo["internal/repository\n(interfaces + pgxpool SQL)"]
    Repo --> DB[("PostgreSQL")]
    Worker["Background Checker\n(internal/service, ENABLE_WORKER=true)"] --> Repo
    Worker -- "SSRF-safe HTTP GET" --> Targets["External HTTP(S) Targets"]
```

## Environment Variables

All configuration comes from environment variables.

| Variable | Default | Required | What it does |
| --- | --- | --- | --- |
| `DATABASE_URL` | — | Yes | PostgreSQL connection URL (`postgres://...` or `postgresql://...`) |
| `PORT` | `8080` | No | TCP port to listen on (`0.0.0.0:$PORT`, `1`–`65535`) |
| `ENABLE_WORKER` | `false` | No | Starts the background checker and retention cleanup loop |
| `RUN_MIGRATIONS` | `false` | No | Runs pending SQL up-migrations from `./migrations` on startup |
| `LOG_LEVEL` | `info` | No | JSON log level: `debug`, `info`, `warn`, or `error` |
| `CHECK_TIMEOUT_SECONDS` | `10` | No | Per-check HTTP timeout in seconds (must be > 0) |
| `WORKER_POOL_SIZE` | `10` | No | Number of concurrent check worker goroutines (must be > 0) |
| `CHECK_RETENTION_DAYS` | `30` | No | Deletes check records older than this many days (must be > 0) |
| `APP_VERSION` | `0.1.0` | No | Value returned as `version` by `GET /` |
| `INSTANCE_ID` | OS hostname | No | Value returned as `instance_id` by `GET /` (`unknown` if hostname lookup fails) |

- **`ENABLE_WORKER`**: Off by default so you can run multiple API instances behind a load balancer without duplicating checks. Turn it on for **one** instance only; the other instances just serve the API. (`.env.example` sets it to `true` for local development.)
- **`RUN_MIGRATIONS`**: Applies SQL migrations in `./migrations` before connecting the pool and starting the server. Turn it on for a single local run or a dedicated startup/migration step, not on many replicas starting at once. (`.env.example` sets it to `true` for local development.)

## Run Locally

Requires Go (`go.mod` targets Go `1.27`) and Docker with Compose.

1. Copy the example environment file:

   ```bash
   cp .env.example .env
   ```

2. Start PostgreSQL:

   ```bash
   docker compose up -d
   ```

3. Wait until the Postgres container healthcheck passes (`healthy`):

   ```bash
   docker compose ps
   ```

   (`docker-compose.yml` runs `pg_isready` every 5 seconds on `uptime-monitor-postgres`.)

4. Load `.env` into your shell (Go does not read `.env` files on its own):

   ```bash
   set -a; source .env; set +a
   ```

5. Start the server:

   ```bash
   go run ./cmd/server
   ```

   With `.env.example` defaults, this applies migrations, connects to Postgres, starts the background worker, and listens on `http://localhost:8080`. Open `http://localhost:8080/ui/` for the web dashboard.

## API Reference

All responses are JSON (except `DELETE`, which returns an empty `204` body).

### Create a monitor — `POST /monitors`

Rules: `name` is required; `url` must use `http` or `https` and include a host; `interval_seconds` must be at least `30`. The request body is capped at 1 MiB, and unknown fields or trailing JSON are rejected.

```bash
curl -s -X POST http://localhost:8080/monitors \
  -H "Content-Type: application/json" \
  -d '{"name":"Example","url":"https://example.com","interval_seconds":60}'
```

Response `201 Created`:

```json
{
  "id": 1,
  "name": "Example",
  "url": "https://example.com",
  "interval_seconds": 60,
  "is_active": true,
  "created_at": "2026-12-23T08:15:00Z"
}
```

### List monitors — `GET /monitors`

Returns all monitors ordered by `id`, each paired with its most recent check (`null` if none exists yet).

```bash
curl -s http://localhost:8080/monitors
```

Response `200 OK`:

```json
[
  {
    "id": 1,
    "name": "Example",
    "url": "https://example.com",
    "interval_seconds": 60,
    "is_active": true,
    "created_at": "2026-12-23T08:15:00Z",
    "latest_check": {
      "id": 12,
      "monitor_id": 1,
      "checked_at": "2026-12-23T08:16:00Z",
      "is_up": true,
      "status_code": 200,
      "response_time_ms": 142
    }
  }
]
```

### Monitor details — `GET /monitors/{id}`

Returns the monitor plus 24-hour uptime metrics. `uptime_24h` is `null` if no checks were recorded in the last 24 hours.

```bash
curl -s http://localhost:8080/monitors/1
```

Response `200 OK`:

```json
{
  "id": 1,
  "name": "Example",
  "url": "https://example.com",
  "interval_seconds": 60,
  "is_active": true,
  "created_at": "2026-12-23T08:15:00Z",
  "uptime_24h": 100,
  "total_checks_24h": 2,
  "up_checks_24h": 2
}
```

### List checks — `GET /monitors/{id}/checks?limit=`

Returns checks newest first. `limit` must be a positive integer; if omitted it defaults to `50`, and values above `500` are capped at `500`. `status_code` and `error` are omitted when empty.

```bash
curl -s "http://localhost:8080/monitors/1/checks?limit=2"
```

Response `200 OK`:

```json
[
  {
    "id": 12,
    "monitor_id": 1,
    "checked_at": "2026-12-23T08:16:00Z",
    "is_up": true,
    "status_code": 200,
    "response_time_ms": 142
  },
  {
    "id": 11,
    "monitor_id": 1,
    "checked_at": "2026-12-23T08:15:00Z",
    "is_up": false,
    "response_time_ms": 1,
    "error": "Get \"http://localhost:8080\": target address is blocked: localhost resolves to 127.0.0.1"
  }
]
```

### Delete a monitor — `DELETE /monitors/{id}`

Deletes the monitor and its checks (`ON DELETE CASCADE`).

```bash
curl -i -X DELETE http://localhost:8080/monitors/1
```

Response: `204 No Content` (empty body).

### Health check — `GET /health`

Pings PostgreSQL with a 2-second timeout.

```bash
curl -s http://localhost:8080/health
```

Response `200 OK`:

```json
{"status":"ok"}
```

If PostgreSQL is unreachable, returns `503 Service Unavailable`:

```json
{"error":"database unavailable"}
```

### Instance info — `GET /`

```bash
curl -s http://localhost:8080/
```

Response `200 OK`:

```json
{"instance_id":"my-machine","version":"0.1.0"}
```

### Errors

Every error response uses the same shape:

```json
{"error":"monitor not found"}
```

| Status | When it happens |
| --- | --- |
| `400` | Invalid JSON, unknown fields, trailing data, failed validation, invalid monitor ID, or invalid `limit` |
| `404` | Monitor ID does not exist, or route does not exist |
| `500` | Unexpected database/server error or recovered handler panic |
| `503` | `GET /health` cannot ping PostgreSQL |

## How Checks Work

- **Scheduling and interval:** When `ENABLE_WORKER=true`, a scheduler polls active monitors on startup and then every 5 seconds. A monitor runs when at least `interval_seconds` (minimum `30`) has passed since it was last scheduled.
- **Timeout:** Each HTTP `GET` request uses `CHECK_TIMEOUT_SECONDS` (default `10s`) for dialing, TLS handshake, response headers, and the full request.
- **Up vs. down:** Final HTTP status codes `200`–`399` (`2xx` and `3xx`) count as `is_up: true`. `4xx`/`5xx`, timeouts, redirect errors (max 10 redirects), unsupported schemes, and blocked addresses count as `is_up: false` and record the error text.
- **Worker pool:** A fixed pool of `WORKER_POOL_SIZE` (default `10`) goroutines reads jobs from a queue sized `2 * WORKER_POOL_SIZE`. If the queue is full, the monitor is skipped for that tick and retried on the next 5-second poll.
- **No overlapping checks per monitor:** An in-memory `inFlight` map prevents a monitor from being queued again while a check for that monitor is still waiting or running.
- **Retention cleanup:** A background loop runs at startup and then every 1 hour, deleting rows from `checks` older than `CHECK_RETENTION_DAYS` (default `30`).

## Security

### No authentication yet

All endpoints are open. Do not expose this service to untrusted networks without putting it behind an authenticated proxy/gateway or adding authentication middleware.

### SSRF protection

The checker blocks requests to non-public targets:

- Loopback (`127.0.0.0/8`, `::1`)
- Private networks (RFC 1918 `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, and IPv6 ULA `fc00::/7`)
- Link-local addresses, including cloud metadata (`169.254.169.254`, `fe80::/10`)
- Unspecified (`0.0.0.0`, `::`) and multicast addresses
- IPv4-mapped IPv6 forms of any of the above (e.g. `::ffff:127.0.0.1`)
- Any hostname that resolves to *at least one* blocked IP, or any non-`http`/`https` scheme

**Why it is checked at connection time:** Checking only when a monitor is created would miss DNS rebinding (a domain returning a public IP at creation and an internal IP later) and redirects pointing to internal hosts. The checker resolves and validates IPs inside `DialContext`, dials the already-validated IP directly, checks the IP again in `net.Dialer.Control` before the OS connect call, and validates each redirect target in `CheckRedirect`.

For example, `POST /monitors` accepts `http://localhost:8080` because its URL syntax is valid, but when the worker checks it, the check is saved as down with `"target address is blocked"`:

```json
{
  "id": 1,
  "monitor_id": 1,
  "checked_at": "2026-12-23T08:15:00Z",
  "is_up": false,
  "response_time_ms": 1,
  "error": "Get \"http://localhost:8080\": target address is blocked: localhost resolves to 127.0.0.1"
}
```

## Testing

All tests are unit tests using fakes and local `httptest` servers—no running PostgreSQL is needed.

```bash
go vet ./...
go test -race ./...
```

What the tests cover:

- `internal/handler/handler_test.go` — `/health` (`200` and `503`), `/`, full monitor and checks lifecycle, JSON error cases (`400`/`404`), and panic recovery (`500`).
- `internal/service/monitor_service_test.go` — monitor input validation, 24-hour uptime math (including `null` when empty and ignoring checks older than 24 hours), `limit` defaults/capping/validation, and delete/not-found cases.
- `internal/service/checker_test.go` — `200`/`302` as up, `500`/timeout/unsupported scheme as down, worker loop execution, and retention cleanup.
- `internal/service/ssrf_test.go` — blocked IP ranges, loopback/private/metadata/unspecified/mixed DNS records, blocked redirects, IP pinning on public hosts, and DNS rebinding protection.

## Deployment Notes

- **Port:** Listens on `0.0.0.0:$PORT` (default `8080`). HTTP timeouts are set (`ReadHeaderTimeout` 5s, `ReadTimeout` 10s, `WriteTimeout` 15s, `IdleTimeout` 60s).
- **Required env vars:** Only `DATABASE_URL` is required. Set `ENABLE_WORKER=true` on **one** instance only. If you use `RUN_MIGRATIONS=true`, run it from a single step/instance and make sure the `./migrations` directory exists relative to the working directory.
- **Load balancer health check:** Use `GET /health` (`200` when Postgres responds within 2s, `503` otherwise).
- **Graceful shutdown:** On `SIGTERM` (or `SIGINT`), the server stops accepting new requests and waits up to 15 seconds for in-flight HTTP requests to finish, then stops the checker scheduler and waits up to 15 seconds for active checks and cleanup to complete before closing the DB pool.
- **Stateless:** All persistent data lives in PostgreSQL. No files are written at runtime.

## Troubleshooting

- **Connection refused to PostgreSQL:** Confirm the container is running and healthy (`docker compose ps`, or check `docker compose logs postgres`). If it is healthy, check that `DATABASE_URL` has the right host, port, user, password, and database name, and that you loaded `.env` into the shell (`set -a; source .env; set +a`).
- **`DATABASE_URL is required`:** Go does not load `.env` automatically. Run `set -a; source .env; set +a` in the same terminal before `go run ./cmd/server`.
- **App exits right away during migrations:** When `RUN_MIGRATIONS=true`, migrations run before the HTTP server starts. If Postgres is not reachable yet, `DATABASE_URL` is invalid, or `./migrations` is missing from the current directory, the server logs `server exited with error` to stderr and exits with code `1`.

## Project Structure

```text
.
├── cmd/server/            # Entry point, config/DB/worker wiring, graceful shutdown
├── internal/config/       # Environment variable loading, defaults, validation
├── internal/handler/      # REST API routes, JSON error helpers, logging/recovery middleware
├── internal/models/       # Domain structs (Monitor, Check, status/uptime views)
├── internal/repository/   # Repository interfaces, pgxpool SQL queries, migration runner
├── internal/service/      # Business rules, uptime calculation, SSRF-safe checker, cleanup
├── migrations/            # SQL up/down migrations for monitors and checks tables
├── web/                   # Static HTML/JS dashboard served at /ui/
├── Dockerfile             # Multi-stage container build
├── docker-compose.yml     # Local PostgreSQL 17 service with healthcheck
└── .env.example           # Sample environment variables for local development
```
