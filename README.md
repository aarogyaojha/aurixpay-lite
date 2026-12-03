# AurixPay Lite

**TL;DR:** AurixPay Lite is a digital-payments monorepo with Go services, PostgreSQL, Redis, and Planned Vue 3 UI, Kafka, and OpenSearch. Steps 1 through 3 are complete (`account-service` auth, customer dashboard with Redis cache, beneficiaries CRUD, concurrency-safe transfers with transactional outbox, and paginated transaction history); staff review, OpenSearch, Kafka notifications, and frontend are Planned.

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
    │   │   ├── account/                          # Customer dashboard reads and Redis cache-aside
    │   │   ├── auth/                             # Bcrypt hashing, dummy timing guard, HS256 JWT
    │   │   ├── beneficiary/                      # Saved recipient CRUD scoped to caller
    │   │   ├── config/                           # Fail-fast env loading and validation
    │   │   ├── httpx/                            # Chi router, JSON error contract, middleware, /healthz
    │   │   ├── money/                            # Strict minor-unit (paisa) parser and formatter
    │   │   ├── platform/                         # Structured JSON logger, pgxpool, redis, migrate runner
    │   │   ├── transaction/                      # Atomic transfers with outbox and paginated history
    │   │   └── user/                             # User repository, login service, /auth/login & /auth/me
    │   └── migrations/
    │       ├── embed.go                          # Exposes embedded *.sql files via embed.FS
    │       ├── 000001_init.up.sql                # Initial account_db schema, indexes, and comments
    │       └── 000001_init.down.sql              # Reverts 000001_init.up.sql
    └── notification-service/                     # Planned: Kafka consumer and notification worker
```

## API Endpoints (`account-service`)

| Method & Path | Auth & Role | Purpose | Status |
| :--- | :--- | :--- | :--- |
| `GET /healthz` | Public | Checks Postgres and Redis connectivity (2s timeout) | Active |
| `POST /api/v1/auth/login` | Public | Authenticates email/password and returns Bearer JWT | Active |
| `GET /api/v1/auth/me` | Bearer JWT | Returns current authenticated user profile | Active |
| `GET /api/v1/dashboard` | Customer JWT | Returns account summary, balance, and last 5 transfers (cached 60s) | Active |
| `GET /api/v1/beneficiaries` | Customer JWT | Lists caller's saved beneficiaries | Active |
| `POST /api/v1/beneficiaries` | Customer JWT | Adds a saved beneficiary (409 on duplicate accountNumber) | Active |
| `DELETE /api/v1/beneficiaries/{id}` | Customer JWT | Deletes caller's beneficiary (404 if missing or foreign) | Active |
| `POST /api/v1/transfers` | Customer JWT | Debits account, inserts transaction and outbox event atomically | Active |
| `GET /api/v1/transactions` | Customer JWT | Paginated customer transfer history (`page`, `pageSize`) | Active |
| Staff review & search endpoints | Staff JWT | Flagged transfer queue, approval, and OpenSearch queries | Planned |

## Status Checklist

### Required Features

- [x] Customer and staff authentication (`POST /api/v1/auth/login`, `GET /api/v1/auth/me`, HS256 JWT, `RequireRole` middleware; UI and refresh tokens Planned)
- [x] Account balance and profile lookup (`GET /api/v1/dashboard` with Redis 60s cache)
- [x] Saved beneficiary management (`GET`, `POST`, `DELETE /api/v1/beneficiaries`)
- [x] Fund transfers with concurrency-safe balance debit and unique reference (`POST /api/v1/transfers` with `FOR UPDATE` lock and outbox)
- [ ] Rule-based transfer flagging and staff review/approval workflow (Planned)
- [ ] Transaction history, filtering, and search via OpenSearch (SQL pagination done in `GET /api/v1/transactions`; search via OpenSearch Planned)
- [ ] Asynchronous transfer and review notifications via transactional outbox and Kafka (`outbox_events` written on transfer; Kafka relay and `notification-service` Planned)

### Technical Requirements

- [ ] Go backend services (`account-service` customer backend done; flagging/staff endpoints and `notification-service` Planned)
- [ ] Vue 3 frontend (Planned)
- [ ] PostgreSQL schema and migrations (`000001_init` and embedded startup runner done; `notification_db` schema Planned)
- [x] Redis integration for caching and rate limiting (`dashboard:{userID}` cache with 60s TTL and fallback active; login rate limiting Planned)
- [ ] Kafka event streaming and outbox relay (Planned)
- [ ] OpenSearch indexing and search queries (Planned)
- [ ] Docker Compose lean setup for 8 GB RAM (`postgres`, `redis`, and `account-service` running with `mem_limit`; Kafka, OpenSearch, `notification-service`, and `frontend` Planned)
- [x] Automated unit and integration tests (unit/handler tests across packages plus `-tags integration` concurrency test against Compose Postgres)

## Test Credentials

Seeded by `docker compose exec account-service /app/seed` using `SEED_PASSWORD` from `.env` (`.env.example` default: `dev-seed-password-change-me`). Also seeds 2 beneficiaries per customer and 8 demo completed transactions for Alice.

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

Run the transfer concurrency integration test against a running Compose PostgreSQL instance:

```bash
cd services/account-service
DATABASE_URL="postgres://aurixpay:changeme_postgres@127.0.0.1:5432/account_db?sslmode=disable" \
  go test -tags integration -count=1 ./internal/transaction -run TestTransferConcurrency_Integration -v
```

## Documentation

- [Contributing Standards](docs/CONTRIBUTING.md)
- [Architecture Overview (Draft)](docs/architecture.md)
- [Database Reference](docs/database.md)
- [Architecture Decisions](docs/decisions.md)
- [Development Log](docs/development-log.md)
- [Notes, Assumptions, and Limitations](docs/NOTES.md)
