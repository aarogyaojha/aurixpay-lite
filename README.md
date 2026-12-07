# AurixPay Lite

**TL;DR:** AurixPay Lite is a digital-payments monorepo with `account-service`, a Kafka outbox relay, `notification-service`, OpenSearch transaction indexing, PostgreSQL, Redis, and a Vue 3 customer frontend. Step 6a adds an idempotent indexer and reindex job; search endpoints and staff workflows remain Planned.

## Prerequisites

- Docker with the Docker Compose plugin (`docker compose`)
- Go (`1.27+` matching `services/account-service/go.mod`)
- Node.js (`20.19+` or `22.12+` required by Vite; tested on `v26.14.0` with `npm 11.21.3`)
- Git

## Quick Start

1. Copy the environment template (never commit `.env`):

   ```bash
   cp .env.example .env
   ```

2. Build and start PostgreSQL, Redis, Kafka, OpenSearch, both Go services, topic initialization, and the one-shot seed and reindex job:

   ```bash
   docker compose up -d --build --wait
   ```

   Both Go services run embedded migrations on startup. Kafka uses PLAINTEXT only inside the private local Compose network. The seed job populates the demo data and index on startup, reports healthy when complete, and exits after a short health-check window so Compose `--wait` can complete.

3. The `seed` service runs automatically during `docker compose up`. To seed and reindex manually:

   ```bash
   docker compose exec account-service /app/seed
   docker compose exec account-service /app/reindex
   ```

4. Verify service health:

   ```bash
   curl http://127.0.0.1:8080/healthz
   curl http://127.0.0.1:8081/healthz
   ```

5. Start the Vue 3 frontend dev server (proxies `/api` to `http://127.0.0.1:8080`):

   ```bash
   cd frontend
   npm install
   npm run dev
   ```

   Open `http://localhost:5173` in your browser.

6. Inspect Kafka events, notification tables, and the transaction index:

   ```bash
   docker compose exec kafka /opt/kafka/bin/kafka-console-consumer.sh \
     --bootstrap-server kafka:9092 --topic transaction-events --from-beginning
   docker compose exec postgres psql -U aurixpay -d notification_db \
     -c 'SELECT * FROM audit_logs ORDER BY id DESC LIMIT 10' \
     -c 'SELECT * FROM notifications ORDER BY id DESC LIMIT 10'
   curl http://127.0.0.1:9200/_cluster/health
   curl http://127.0.0.1:9200/transactions-v1/_mapping
   curl http://127.0.0.1:9200/transactions-v1/_count
   curl 'http://127.0.0.1:9200/transactions-v1/_search?size=1'
   ```

7. Stop services (add `-v` to wipe database and Kafka volumes so Postgres init scripts can re-run):

   ```bash
   docker compose down
   ```

## Repository Layout

```text
aurixpay-lite/
├── .env.example                                  # Placeholder env vars for local Compose and binaries
├── .gitignore                                    # Ignores .env, certs, logs, build outputs, IDE & AI files
├── docker-compose.yml                            # Compose stack (Postgres, Redis, Kafka, OpenSearch, Go services and seed job)
├── docker/
│   └── postgres/
│       └── init/
│           └── 01-create-notification-db.sql     # Creates notification_db on first Postgres boot
├── docs/                                         # Project documentation
├── frontend/                                     # Vue 3 + TypeScript + Tailwind v4 customer app
│   ├── vite.config.ts                            # Vite dev server with /api proxy to 127.0.0.1:8080
│   └── src/
│       ├── api/                                  # Fetch wrapper, types, and resource API modules
│       ├── components/                           # AppShell and shared accessible UI components
│       ├── composables/                          # Toast notifications composable
│       ├── router/                               # Auth and role-based route guards
│       ├── stores/                               # Pinia auth store (sessionStorage persistence)
│       ├── utils/                                # BigInt money parser/formatter and date helper
│       └── views/                                # Login, Dashboard, Beneficiaries, Send, History, Staff placeholder
└── services/
    ├── account-service/
    │   ├── Dockerfile                            # Multi-stage static Go build (non-root alpine runtime)
    │   ├── go.mod                                # Go 1.27 module dependencies
    │   ├── cmd/
    │   │   ├── server/main.go                    # HTTP server wiring, auto-migrations, graceful shutdown
    │   │   ├── reindex/main.go                   # Keyset-paged OpenSearch rebuild command
    │   │   └── seed/main.go                      # Idempotent development user/account seeder
    │   ├── internal/
    │   │   ├── account/                          # Customer dashboard reads and Redis cache-aside
    │   │   ├── auth/                             # Bcrypt hashing, dummy timing guard, HS256 JWT
    │   │   ├── beneficiary/                      # Saved recipient CRUD scoped to caller
    │   │   ├── config/                           # Fail-fast env loading and validation
    │   │   ├── httpx/                            # Chi router, JSON error contract, middleware, /healthz
    │   │   ├── indexer/                          # Kafka consumer group and DLQ handling for search indexing
    │   │   ├── money/                            # Strict minor-unit (paisa) parser and formatter
    │   │   ├── platform/                         # Structured JSON logger, pgxpool, redis, migrate runner
    │   │   ├── reindex/                           # Keyset-paged transaction index rebuild
    │   │   ├── search/                            # Bounded OpenSearch HTTP client and strict mapping
    │   │   ├── transaction/                      # Atomic transfers with outbox and paginated history
    │   │   └── user/                             # User repository, login service, /auth/login & /auth/me
    │   └── migrations/
    │       ├── embed.go                          # Exposes embedded *.sql files via embed.FS
    │       ├── 000001_init.up.sql                # Initial account_db schema, indexes, and comments
    │       └── 000001_init.down.sql              # Reverts 000001_init.up.sql
    └── notification-service/
        ├── Dockerfile                             # CGO-free multi-stage build and non-root runtime
        ├── cmd/server/                            # Kafka group consumer, health server, migrations, shutdown
        ├── internal/                               # Consumer, audit, notification, config, platform, and health layers
        └── migrations/                             # Embedded notification_db schema
```

## API Endpoints (`account-service`)

| Method & Path | Auth & Role | Purpose | Status |
| :--- | :--- | :--- | :--- |
| `GET /healthz` | Public | Checks Postgres and Redis connectivity (2s timeout), independent of Kafka | Active |
| `POST /api/v1/auth/login` | Public | Authenticates email/password and returns Bearer JWT | Active |
| `GET /api/v1/auth/me` | Bearer JWT | Returns current authenticated user profile | Active |
| `GET /api/v1/dashboard` | Customer JWT | Returns account summary, balance, and last 5 transfers (cached 60s) | Active |
| `GET /api/v1/beneficiaries` | Customer JWT | Lists caller's saved beneficiaries | Active |
| `POST /api/v1/beneficiaries` | Customer JWT | Adds a saved beneficiary (409 on duplicate accountNumber) | Active |
| `DELETE /api/v1/beneficiaries/{id}` | Customer JWT | Deletes caller's beneficiary (404 if missing or foreign) | Active |
| `POST /api/v1/transfers` | Customer JWT | Debits account, inserts transaction and outbox event atomically | Active |
| `GET /api/v1/transactions` | Customer JWT | Paginated customer transfer history (`page`, `pageSize`) | Active |
| Staff review & search endpoints | Staff JWT | Flagged transfer queue, approval, and OpenSearch queries | Planned |

The frontend HTTP client applies a 15 second request timeout, combines it with caller cancellation, and reports invalid JSON on successful responses as `INVALID_RESPONSE`.

The account outbox relay enforces a hard publish deadline independently of Kafka client cancellation. A publish that completes after its transaction rolls back can be duplicated on retry, so consumers must be idempotent. `account-service` also indexes immutable transaction fields from Kafka and provides `/app/reindex` as a Postgres-backed recovery path.

## Local Services

| Service | Host port | Health |
| :--- | :--- | :--- |
| `account-service` | `127.0.0.1:8080` | Postgres and Redis |
| `notification-service` | `127.0.0.1:8081` | Postgres and Kafka |
| PostgreSQL | `127.0.0.1:5432` | `account_db` and `notification_db` |
| Redis | `127.0.0.1:6379` | Dashboard cache |
| Kafka | No host port | Internal broker at `kafka:9092` |
| OpenSearch | `127.0.0.1:9200` | Single-node transaction index, security plugin disabled for local development |

## Status Checklist

### Required Features

- [x] Customer and staff authentication (`POST /api/v1/auth/login`, `GET /api/v1/auth/me`, HS256 JWT, `RequireRole` middleware, Vue login + `/staff` placeholder; refresh tokens Planned)
- [x] Account balance and profile lookup (`GET /api/v1/dashboard` with Redis 60s cache + Dashboard view)
- [x] Saved beneficiary management (`GET`, `POST`, `DELETE /api/v1/beneficiaries` + Beneficiaries view)
- [x] Fund transfers with concurrency-safe balance debit and unique reference (`POST /api/v1/transfers` with `FOR SHARE`/`FOR UPDATE` locks and outbox + Send money view)
- [ ] Rule-based transfer flagging and staff review/approval workflow (Planned)
- [x] Immutable transaction indexing in OpenSearch with Kafka retry/DLQ handling and a Postgres reindex command
- [ ] Transaction search API and UI (SQL pagination backend + History view done; search endpoint Planned)
- [x] Asynchronous completed-transfer events via transactional outbox, Kafka, and idempotent notification consumer (review notifications Planned)

### Technical Requirements

- [x] Go backend services (`account-service` customer backend and `notification-service` event consumer; flagging/staff endpoints Planned)
- [x] Vue 3 frontend (customer views, auth store, router guards, API wrapper, and BigInt money utils done; staff screens and search UI Planned)
- [x] PostgreSQL schema and migrations (embedded startup migrations for `account_db` and `notification_db`)
- [x] Redis integration for caching and rate limiting (`dashboard:{userID}` cache with 60s TTL and fallback active; login rate limiting Planned)
- [x] Kafka event streaming and outbox relay (completed transfer events)
- [x] `notification-service` audit and notification persistence
- [x] OpenSearch transaction indexing, search-indexer consumer group, and reindex command
- [ ] OpenSearch search queries (Planned)
- [x] Docker Compose lean setup for 8 GB RAM (`postgres`, `redis`, KRaft Kafka, both Go services; bounded container memory)
- [x] Automated unit and integration tests (Go unit/handler + `-tags integration` tests and Vitest frontend unit/component tests)

## Test Credentials

Seeded by `docker compose exec account-service /app/seed` using `SEED_PASSWORD` from `.env` (`.env.example` default: `dev-seed-password-change-me`). Also seeds 2 beneficiaries per customer and 8 demo completed transactions for Alice.

| Email | Role | Account & Initial Balance | Password |
| :--- | :--- | :--- | :--- |
| `staff@aurix.test` | `staff` | None | Value of `SEED_PASSWORD` |
| `alice@aurix.test` | `customer` | Generated `AURIX...`, `50000.00 NPR` | Value of `SEED_PASSWORD` |
| `bob@aurix.test` | `customer` | Generated `AURIX...`, `15000.50 NPR` | Value of `SEED_PASSWORD` |
| `carol@aurix.test` | `customer` | Generated `AURIX...`, `2500.00 NPR` | Value of `SEED_PASSWORD` |

## Running Tests

Run static analysis, unit/HTTP tests, and integration tests for `account-service`:

```bash
cd services/account-service
go vet ./...
go test ./...
go vet -tags integration ./...
```

Run static analysis and unit tests for `notification-service`:

```bash
cd services/notification-service
go vet ./...
go test ./...
```

Run the Postgres integration tests against a running Compose PostgreSQL instance:

```bash
cd services/account-service
DATABASE_URL="postgres://aurixpay:changeme_postgres@127.0.0.1:5432/account_db?sslmode=disable" \
  go test -tags integration -count=1 ./... -v
```

Run frontend linting, type-checking, unit/component tests, and production build:

```bash
cd frontend
npm run lint
npm run type-check
npm run test
npm run build
```

## Documentation

- [Contributing Standards](docs/CONTRIBUTING.md)
- [Architecture Overview (Draft)](docs/architecture.md)
- [Database Reference](docs/database.md)
- [Architecture Decisions](docs/decisions.md)
- [Development Log](docs/development-log.md)
- [Notes, Assumptions, and Limitations](docs/NOTES.md)

### Staff endpoints

| Method | Path | Role | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/staff/transactions` | `staff` | List transactions with optional `status`, `from`, `to`, `minAmount`, `maxAmount`, `page`, `pageSize` filters |
| `PATCH` | `/api/v1/staff/transactions/{id}/status` | `staff` | Update transaction status to `flagged` or `approved` |
