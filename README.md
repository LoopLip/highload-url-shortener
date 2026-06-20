# Highload URL Shortener & Analytics Service

[![Go](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go)](https://golang.org)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16+-336791?logo=postgresql)](https://postgresql.org)
[![Redis](https://img.shields.io/badge/Redis-7+-DC382D?logo=redis)](https://redis.io)

A production-ready, high-performance URL shortener with asynchronous analytics, designed for high-load scenarios. Built with **Clean Architecture**, **Cache-Aside pattern**, **HyperLogLog** for cardinality estimation, and a **separate worker** for batch aggregation.

---

## Features

- **🔗 URL Shortening** — Generate short links via Base62 encoding of Sonyflake IDs (time-ordered, distributed-safe).
- **🚀 Async Analytics** — Click tracking is fully asynchronous. The redirect handler never blocks on DB writes.
- **📊 Unique Visitors via HyperLogLog** — Uses Redis PFADD for memory-efficient unique visitor counting (∼1.5% error, constant 12KB per key regardless of cardinality).
- **🛡️ Cache Stampede Protection** — `golang.org/x/sync/singleflight` deduplicates concurrent cache misses. Only one goroutine hits the DB; others wait for its result.
- **⏱️ Cache-Aside Pattern** — Redis cache (24h TTL). On miss: fetch from DB → populate cache → return.
- **🏭 Background Worker** — Separate process (`cmd/worker`) periodically aggregates stats from Redis SCAN → batch UPSERT into PostgreSQL.
- **🔐 Rate Limiting** — Per-IP token bucket middleware with periodic stale entry cleanup.
- **📈 Built-in Profiling** — pprof endpoints at `/debug/pprof`.
- **🎯 Graceful Shutdown** — Both API and worker handle SIGINT/SIGTERM with configurable timeout.
- **🆔 Idempotency** — `Idempotency-Key` header prevents duplicate link creation.
- **📦 Containerized** — Docker Compose for local development (Postgres + Redis).

---

## Architecture Decisions

### Why Sonyflake + Base62?

[Sonyflake](https://github.com/sony/sonyflake) is a distributed unique ID generator inspired by Snowflake. It generates 64-bit IDs that are:
- **Time-ordered** (millisecond precision) — enables efficient B-tree indexing.
- **Distributed-safe** — supports up to 65535 worker nodes.
- **Lock-free** — `NextID()` is goroutine-safe, no mutex needed.

Base62 encoding produces compact, URL-friendly short codes (e.g., `0a3F2k`).

### Why HyperLogLog for Unique Visitors?

HyperLogLog (Redis `PFADD`/`PFCOUNT`) estimates set cardinality using constant memory (~12KB per key) regardless of the number of unique elements. This avoids storing millions of IPs. The trade-off is ∼1.5% standard error, which is acceptable for analytics dashboards.

### Why Singleflight for Cache Stampede?

Without protection, N concurrent requests for a missing cache key would cause N DB queries. `singleflight.Group` ensures only one goroutine executes the DB call; the rest share its result. This prevents:
- DB connection pool exhaustion
- Thundering herd on cache expiry
- Redundant queries under high load

### Why a Separate Worker Process?

Analytics aggregation (SCAN → batch INSERT) could compete with API latency if done inline. By running a separate `cmd/worker` process:
- The API server is never blocked by aggregation.
- Batch operations can be tuned independently (batch size, interval).
- The worker can be scaled separately (e.g., run fewer worker replicas).

### Why Redis Pipeline for Stats Increment?

Using `TxPipeline()` (`MULTI`/`EXEC`), we batch `INCR` (total clicks) and `PFADD` (unique visitor) into a single round-trip. This is critical for the redirect hot path — we minimize Redis latency per request.

---

## Database Schema

```sql
CREATE TABLE links (
    id BIGINT PRIMARY KEY,                          -- Sonyflake ID
    short_code VARCHAR(10) UNIQUE NOT NULL,          -- Base62 short code
    original_url TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_links_short_code ON links(short_code);
CREATE INDEX idx_links_original_url ON links(original_url);

CREATE TABLE link_stats_daily (
    link_id BIGINT NOT NULL REFERENCES links(id) ON DELETE CASCADE,
    stat_date DATE NOT NULL DEFAULT CURRENT_DATE,
    total_clicks BIGINT NOT NULL DEFAULT 0,
    unique_visitors BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (link_id, stat_date)
);

CREATE INDEX idx_link_stats_daily_link_id ON link_stats_daily(link_id);
```

### Redis Keys

| Key Pattern | Type | Example |
|---|---|---|
| `link:{short_code}` | String | `link:abc123` → `https://example.com` |
| `stats:{short_code}:total` | String (counter) | `stats:abc123:total` → `42` |
| `stats:{short_code}:unique` | HyperLogLog | `stats:abc123:unique` |

---

## Project Structure

```
├── cmd/
│   ├── api/                    # HTTP API server
│   │   └── main.go
│   └── worker/                 # Background stats aggregator
│       └── main.go
├── internal/
│   ├── config/                 # Environment-based configuration
│   ├── delivery/http/          # Gin handlers, router, middleware
│   ├── domain/                 # Core domain models
│   ├── pkg/idgen/              # Sonyflake + Base62 ID generation
│   ├── repository/
│   │   ├── cache/              # Cache interface + Redis implementation
│   │   ├── postgres/           # PostgreSQL repository implementations
│   │   └── mock/               # Generated mocks for testing
│   ├── usecase/                # Business logic layer
│   └── worker/                 # Aggregator logic
├── migrations/                 # SQL migrations
├── docker-compose.yml          # Local infrastructure
├── Makefile                    # Build & run commands
├── loadtest.js                 # k6 load test script
└── README.md
```

---

## Quick Start

### Prerequisites

- Go 1.23+
- Docker & Docker Compose
- [golangci-lint](https://golangci-lint.run/) (optional, for linting)
- [k6](https://k6.io/) (optional, for load testing)

### Run Locally

```bash
# 1. Start infrastructure (Postgres + Redis)
make compose-up

# 2. Run database migrations
make migrate-up

# 3. Start API server (in one terminal)
make run

# 4. Start worker (in another terminal)
make worker
```

### Environment Variables

| Variable | Default | Description |
|---|---|---|
| `HTTP_PORT` | `8080` | API server port |
| `HTTP_READ_TIMEOUT` | `10` | Read timeout (seconds) |
| `HTTP_WRITE_TIMEOUT` | `10` | Write timeout (seconds) |
| `POSTGRES_DSN` | `postgres://shortener:shortener_secret@localhost:5432/shortener_db?sslmode=disable` | PostgreSQL connection string |
| `REDIS_DSN` | `redis://localhost:6379/0` | Redis connection string |
| `ENV` | `local` | Environment (`local` or `prod`) |

### API Endpoints

| Method | Path | Description |
|---|---|---|
| `POST` | `/api/v1/links` | Create short link (requires `Idempotency-Key` header) |
| `GET` | `/{short_code}` | Redirect to original URL |
| `GET` | `/api/v1/links/{short_code}/stats` | Get click statistics |
| `GET` | `/health` | Health check |
| `GET` | `/debug/pprof/*` | pprof profiling |

#### Create Short Link

```bash
curl -X POST http://localhost:8080/api/v1/links \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: unique-key-123" \
  -d '{"original_url": "https://example.com/very/long/url"}'
```

Response:
```json
{
  "short_code": "abc123",
  "short_url": "http://localhost:8080/abc123"
}
```

#### Get Statistics

```bash
curl http://localhost:8080/api/v1/links/abc123/stats
```

Response:
```json
{
  "short_code": "abc123",
  "total_clicks": 42,
  "unique_clicks": 15,
  "last_updated": "2026-06-20T12:00:00Z"
}
```

---

## Data Flow

```
                    ┌──────────────────┐
                    │   Client (curl)   │
                    └────────┬─────────┘
                             │ POST /api/v1/links
                             ▼
                    ┌──────────────────┐
                    │   Gin Router     │
                    │  (Rate Limiter,  │
                    │   Logger, ReqID) │
                    └────────┬─────────┘
                             ▼
                    ┌──────────────────┐
                    │ LinkUseCase.Get  │
                    │                  │
                    │ 1. Redis GET     │◄──── Cache hit → return
                    │ 2. Singleflight  │◄──── Cache miss → dedup
                    │ 3. DB SELECT     │
                    │ 4. Redis SET     │
                    │ 5. async INCR +  │◄──── Async analytics
                    │    PFADD (Redis) │
                    └────────┬─────────┘
                             │
                             ▼
                    ┌──────────────────┐
                    │ 308 Redirect     │
                    └──────────────────┘

    ┌──────────────────────────────────────────────┐
    │              Worker (every 1m)                │
    │  ┌──────────┐    ┌─────────────────────────┐  │
    │  │ Redis    │───►│ PostgreSQL Batch UPSERT  │  │
    │  │ SCAN     │    │ (link_stats_daily)       │  │
    │  └──────────┘    └─────────────────────────┘  │
    └──────────────────────────────────────────────┘
```

---

## Testing & Profiling

### Unit Tests

```bash
make test
```

Runs all tests with race detection enabled (`-race`).

### Load Testing with k6

```bash
make load-test
```

The `loadtest.js` script simulates concurrent users creating links and performing redirects.

### Profiling with pprof

1. Start the server.
2. Collect profiles:

```bash
# CPU profile (30s)
go tool pprof http://localhost:8080/debug/pprof/profile?seconds=30

# Heap profile
go tool pprof http://localhost:8080/debug/pprof/heap

# Goroutine dump
go tool pprof http://localhost:8080/debug/pprof/goroutine
```

3. Analyze in interactive mode:

```pprof
(pprof) top10
(pprof) web
(pprof) traces
```

### GC & STW Monitoring

```bash
# Enable GC logging
GODEBUG=gctrace=1 go run cmd/api/main.go

# Or use pprof trace
curl -o trace.out http://localhost:8080/debug/pprof/trace?seconds=5
go tool trace trace.out
```

### Testcontainers for Integration Tests

The project uses [testcontainers-go](https://github.com/testcontainers/testcontainers-go) for repository tests, spinning up real Postgres/Redis instances in Docker containers.

```bash
# Run all tests (including integration)
make test
```

---

## Performance Considerations

- **Redis on hot path**: Each redirect does 1 GET (cache hit) or 1 GET + 1 SET + singleflight overhead (cache miss). Async stats use 1 pipeline round-trip.
- **Batch aggregation**: The worker collects stats every 60s, preventing per-click DB writes.
- **Connection pooling**: pgxpool with default MaxConns (5 per CPU) for efficient DB multiplexing.
- **GOMAXPROCS**: Automatically configured via `go.uber.org/automaxprocs` for optimal CPU utilization in containers.
- **Memory-efficient analytics**: HyperLogLog uses ~12KB per link regardless of unique visitor count.

---

## License

[MIT](LICENSE)