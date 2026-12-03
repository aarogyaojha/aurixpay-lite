# AurixPay Lite

**TL;DR:** AurixPay Lite is a digital-payments monorepo with Go services, PostgreSQL, Redis, and Planned Vue 3 UI, Kafka, and OpenSearch. Step 1 (Compose baseline and `account_db` schema) and Step 2 (`account-service` foundation, embedded startup migrations, idempotent seed, and JWT auth) are complete; transfers, notifications, and UI are Planned.

## Prerequisites

- Docker with the Docker Compose plugin (`docker compose`)
- Go (`1.27+` matching `services/account-service/go.mod`)
- Node.js LTS (Planned, for `frontend/` in later steps)
- Git

## Quick Start

1. Copy the environment template (never commit `.env`):

   ```bash
   cp .env.example .env
   ```

2. Build and start PostgreSQL, Redis, and `account-service` (migrations run automatically on server start):

   ```bash
   docker compose up -d --build --wait
   ```

3. Seed development users and customer accounts (idempotent; safe to run repeatedly):

   ```bash
   docker compose exec account-service /app/seed
   ```

4. Verify service health:

   ```bash
   curl http://127.0.0.1:8080/healthz
   ```

5. Stop services (add `-v` to wipe database volumes so Postgres init scripts can re-run):

   ```bash
   docker compose down
   ```

## Repository Layout

```text
aurixpay-lite/
├── .env.example                                  # Placeholder env vars for local Compose and binaries
├── .gitignore                                    # Ignores .env, certs, logs, build outputs, IDE & AI files
├── docker-compose.yml                            # Compose stack (postgres, redis, account-service)
├── docker/
│   └── postgres/
│       └── init/
│           └── 01-create-notification-db.sql     # Creates notification_db on first Postgres boot
├── docs/                                         # Project documentation
├── frontend/                                     # Planned: Vue 3 web application
└── services/
    ├── account-service/
    │   ├── Dockerfile                            # Multi-stage static Go build (non-root alpine runtime)
    │   ├── go.mod                                # Go 1.27 module dependencies
    │   ├── cmd/
    │   │   ├── server/main.go                    # HTTP server wiring, auto-migrations, graceful shutdown
    │   │   └── seed/main.go                      # Idempotent development user/account seeder
    │   ├── internal/
    │   │   ├── auth/                             # Bcrypt hashing, dummy timing guard, HS256 JWT
    │   │   ├── config/                           # Fail-fast env loading and validation
    │   │   ├── httpx/                            # Chi router, JSON error contract, middleware, /healthz
    │   │   ├── platform/                         # Structured JSON logger, pgxpool, redis, migrate runner
    │   │   └── user/                             # User repository, login service, /auth/login & /auth/me
    │   └── migrations/
    │       ├── embed.go                          # Exposes embedded *.sql files via embed.FS
    │       ├── 000001_init.up.sql                # Initial account_db schema, indexes, and comments
    │       └── 000001_init.down.sql              # Reverts 000001_init.up.sql
    └── notification-service/                     # Planned: Kafka consumer and notification worker
```

## Status Checklist

### Required Features

- [x] Customer and staff authentication (`POST /api/v1/auth/login`, `GET /api/v1/auth/me`, HS256 JWT, `RequireRole` middleware; UI and refresh tokens Planned)
- [ ] Account balance and profile lookup (Planned)
- [ ] Saved beneficiary management (Planned)
- [ ] Fund transfers with concurrency-safe balance debit and unique reference (Planned)
- [ ] Rule-based transfer flagging and staff review/approval workflow (Planned)
- [ ] Transaction history, filtering, and search via OpenSearch (Planned)
- [ ] Asynchronous transfer and review notifications via transactional outbox and Kafka (Planned)

### Technical Requirements

- [ ] Go backend services (`account-service` auth foundation and healthz done; transfer/beneficiary modules and `notification-service` Planned)
- [ ] Vue 3 frontend (Planned)
- [ ] PostgreSQL schema and migrations (`000001_init` and embedded startup runner done; `notification_db` schema Planned)
- [ ] Redis integration for caching and rate limiting (`redis:7-alpine` connected and checked in `/healthz`; caching and rate limiting Planned)
- [ ] Kafka event streaming and outbox relay (Planned)
- [ ] OpenSearch indexing and search queries (Planned)
- [ ] Docker Compose lean setup for 8 GB RAM (`postgres`, `redis`, and `account-service` running with `mem_limit`; Kafka, OpenSearch, `notification-service`, and `frontend` Planned)
- [ ] Automated unit and integration tests (`auth`, `config`, `httpx`, and `user` unit/handler tests added; remaining modules and integration tests Planned)

## Test Credentials

Seeded by `docker compose exec account-service /app/seed` using `SEED_PASSWORD` from `.env` (`.env.example` default: `dev-seed-password-change-me`):

| Email | Role | Account & Initial Balance | Password |
| :--- | :--- | :--- | :--- |
| `staff@aurix.test` | `staff` | None | Value of `SEED_PASSWORD` |
| `alice@aurix.test` | `customer` | Generated `AURIX...`, `50000.00 NPR` | Value of `SEED_PASSWORD` |
| `bob@aurix.test` | `customer` | Generated `AURIX...`, `15000.50 NPR` | Value of `SEED_PASSWORD` |
| `carol@aurix.test` | `customer` | Generated `AURIX...`, `2500.00 NPR` | Value of `SEED_PASSWORD` |

## Running Tests

Run static analysis and unit/HTTP tests for `account-service`:

```bash
cd services/account-service
go vet ./...
go test ./... -v
```

End-to-end integration tests against live Postgres/Redis containers are Planned for later steps.

## Documentation

- [Contributing Standards](docs/CONTRIBUTING.md)
- [Architecture Overview (Draft)](docs/architecture.md)
- [Database Reference](docs/database.md)
- [Architecture Decisions](docs/decisions.md)
- [Development Log](docs/development-log.md)
- [Notes, Assumptions, and Limitations](docs/NOTES.md)
