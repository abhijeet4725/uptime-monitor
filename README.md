# Uptime Monitor

A stateless, 12-factor backend service in Go for monitoring HTTP/HTTPS endpoints, storing check history in PostgreSQL, and exposing a REST API.

> **Security notice:** This API has **no authentication or authorization yet**. Do not expose it directly to the public internet without placing it behind an authenticated proxy/gateway or adding auth middleware first.

## Architecture

Layered design with one-way dependencies (`handler → service → repository → models`) and zero global state:

```mermaid
flowchart LR
    Client["Client / Load Balancer"] --> Handler["internal/handler\n(net/http + middleware)"]
    Handler --> Service["internal/service\n(MonitorService + Checker)"]
    Service --> Repo["internal/repository\n(interfaces + pgxpool SQL)"]
    Repo --> DB[("PostgreSQL")]
    Service -. "ENABLE_WORKER=true\nSSRF-safe HTTP GET" .-> Targets["External HTTP(S) Targets"]
```

- `cmd/server/main.go` — wiring, optional migrations, HTTP server, optional worker, graceful shutdown.
- `internal/config/` — configuration loaded strictly from environment variables.
- `internal/models/` — domain structs (`Monitor`, `Check`, status/uptime views).
- `internal/repository/` — repository interfaces, PostgreSQL (`pgxpool`) SQL implementation, and `golang-migrate` runner.
- `internal/service/` — validation, 24h uptime calculation, SSRF-protected HTTP checker, bounded worker pool, and retention cleanup job.
- `internal/handler/` — Go 1.22+ `net/http` routes, JSON error helpers, panic recovery, and structured JSON request logging.
- `migrations/` — SQL schema migrations (`001_create_tables.{up,down}.sql`).

The checker validates target IPs at dial time (blocking loopback, private, link-local including `169.254.169.254`, unspecified, and multicast ranges) and blocks redirects to disallowed schemes or hosts.

## Environment Variables

| Variable | Default | Required | Description |
| --- | --- | --- | --- |
| `DATABASE_URL` | — | Yes | PostgreSQL connection URL (`postgres://...`) |
| `PORT` | `8080` | No | Port to listen on (`0.0.0.0:$PORT`) |
| `ENABLE_WORKER` | `false` | No | Set `true` on **one** instance to run checks and retention cleanup |
| `RUN_MIGRATIONS` | `false` | No | Set `true` to run SQL migrations from `./migrations` on startup |
| `LOG_LEVEL` | `info` | No | `debug`, `info`, `warn`, or `error` |
| `CHECK_TIMEOUT_SECONDS` | `10` | No | Per-check HTTP timeout in seconds |
| `WORKER_POOL_SIZE` | `10` | No | Number of concurrent check worker goroutines |
| `CHECK_RETENTION_DAYS` | `30` | No | Delete check records older than this many days |
| `APP_VERSION` | `0.1.0` | No | Reported by `GET /` |
| `INSTANCE_ID` | hostname | No | Reported by `GET /` |

## Running Locally

1. Start PostgreSQL (once `docker-compose.yml` is added in the final chunk, or point `DATABASE_URL` at an existing Postgres instance).
2. Run the server with migrations and the worker enabled:

```bash
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/uptime_monitor?sslmode=disable"
export RUN_MIGRATIONS=true
export ENABLE_WORKER=true
go run ./cmd/server
```

3. Quick verification:

```bash
curl http://localhost:8080/health
curl http://localhost:8080/
```
