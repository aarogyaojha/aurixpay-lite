# Development Log

**TL;DR:** Chronological record of each AurixPay Lite build step, summarizing what was built, architectural rationale, commands run, verification output, and operational gotchas.

## Step 1: Repository Skeleton, Lean Compose Baseline, and Initial Schema

### Summary

Set up the `aurixpay-lite` monorepo folder layout, `.gitignore`, `.env.example`, and a resource-bounded Docker Compose configuration for PostgreSQL 16 and Redis 7. Created the initial `account_db` schema migration (`users`, `accounts`, `beneficiaries`, `transactions`, `outbox_events`) with SQL comments and indexes, initialized the `account-service` Go module, and added project documentation.

### Details

- **Compose services and memory limits:**
  - `docker-compose.yml` uses project name `aurixpay`.
  - `postgres` (`postgres:16-alpine`): default DB `account_db`, init script `docker/postgres/init/01-create-notification-db.sql` creating `notification_db`, port bound to `127.0.0.1:5432`, named volume `postgres_data`, `pg_isready` healthcheck, `mem_limit: 256m`.
  - `redis` (`redis:7-alpine`): password via `--requirepass ${REDIS_PASSWORD}`, `--maxmemory 64mb`, `--maxmemory-policy allkeys-lru`, port bound to `127.0.0.1:6379`, `redis-cli ping` healthcheck via `REDISCLI_AUTH`, `mem_limit: 96m`.
- **Schema and outbox table:**
  - Added `services/account-service/migrations/000001_init.up.sql` and `.down.sql` for `users`, `accounts`, `beneficiaries`, `transactions`, and `outbox_events`.
  - `outbox_events` (`id BIGSERIAL`, `event_type`, `payload JSONB`, `created_at`, nullable `published_at`) enables atomic domain event recording inside the same database transaction as balance and transaction writes, with a partial index `idx_outbox_events_unpublished` (`WHERE published_at IS NULL`) for fast relay polling.
  - Added `COMMENT ON TABLE` and `COMMENT ON COLUMN` descriptions plus SQL reason comments above every index.
- **Go module and documentation:**
  - Initialized `services/account-service/go.mod` with module `github.com/aarogyaojha/aurixpay-lite/services/account-service`.
  - Created `README.md`, `docs/CONTRIBUTING.md`, `docs/database.md`, `docs/decisions.md`, `docs/architecture.md` (Draft), `docs/development-log.md`, and `docs/NOTES.md`.
- **Gotchas:**
  1. Postgres `/docker-entrypoint-initdb.d` scripts run only on first volume creation; if `postgres_data` already exists, `01-create-notification-db.sql` will not run until volumes are removed with `docker compose down -v`.
  2. `.env` must be copied from `.env.example` before running `docker compose up -d` because `docker-compose.yml` uses required variable syntax (`:?`) with no hardcoded credential fallbacks.
  3. The `POSTGRES_USER` value in `.env` must match every `psql` command and service connection string (and on hosts using Docker Desktop, `docker-desktop.service` must be running).
- **Commands run and verification output:**
  - `cp .env.example .env && docker compose up -d --wait` -> both `aurixpay-postgres-1` and `aurixpay-redis-1` reached `Healthy`.
  - `docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U aurixpay -d account_db < services/account-service/migrations/000001_init.up.sql` -> created all 5 tables, 3 indexes, and table/column comments cleanly.
  - `docker compose exec -T postgres psql -U aurixpay -d account_db -c "\dt" -c "\d accounts" -c "\d outbox_events" -c "\dt+" -c "\d+ transactions"` -> verified 5 tables (`accounts`, `beneficiaries`, `outbox_events`, `transactions`, `users`), `accounts.balance` `CHECK (balance >= 0)`, `outbox_events` partial index `WHERE published_at IS NULL`, table descriptions via `\dt+`, and column comments on `transactions` via `\d+ transactions`.
  - `docker compose down -v && rm -f .env` -> removed containers, network, `aurixpay_postgres_data` volume, and temporary `.env`.

## Step 2: `account-service` Foundation and Authentication

### Summary

Built the layered `account-service` Go foundation (`config`, `platform`, `auth`, `httpx`, `user`), embedded startup SQL migrations, graceful HTTP server (`cmd/server`), and idempotent database seeder (`cmd/seed`). Added multi-stage `Dockerfile` and `account-service` Compose integration (`64m` memory limit), unit/handler tests using stdlib `testing` and `httptest`, and updated project docs.

### Details

- **Config and platform (`internal/config`, `internal/platform`):**
  - Fail-fast env loading for `HTTP_PORT`, `DATABASE_URL`, `REDIS_ADDR`, `REDIS_PASSWORD`, `JWT_SECRET` (>= 32 chars), `JWT_TTL` (default `60m`), `LOG_LEVEL`, plus `SEED_PASSWORD` for `cmd/seed`.
  - Added bounded `pgxpool` (`MaxConns=10`), `go-redis` v9 client, JSON `slog` logger, and startup `golang-migrate` runner using `migrations.FS` (`//go:embed *.sql`) and the `pgx/v5` database driver.
- **Auth, HTTP middleware, and user module (`internal/auth`, `internal/httpx`, `internal/user`):**
  - Bcrypt cost `12` hashing plus runtime-generated dummy hash (`VerifyDummyPassword`) so unknown emails and wrong passwords take uniform CPU time and return identical `401 INVALID_CREDENTIALS` responses.
  - HS256 JWT manager (`sub`, `role`, `iat`, `exp`, `iss`) pinning `HS256` inside both `WithValidMethods` and the key callback to block algorithm confusion.
  - Canonical JSON error envelope (`{"error":{"code","message","details"}}`), `RequestID`, `Recover`, `AccessLog` (never logging headers/passwords/tokens), `Authenticate`, `RequireRole`, and `/healthz` (2s ping timeout on Postgres and Redis).
  - Clean `handler -> service -> repository` layering with interfaces for unit testing (`POST /api/v1/auth/login`, `GET /api/v1/auth/me`).
- **Seed, Dockerfile, and Compose:**
  - `cmd/seed` idempotently upserts `staff@aurix.test` and 3 customers (`alice@aurix.test`, `bob@aurix.test`, `carol@aurix.test`) with `NPR` accounts via `ON CONFLICT`.
  - Multi-stage `Dockerfile` (`golang:1.27-alpine` -> `alpine:3.21` non-root `appuser`, `CGO_ENABLED=0`) building `/app/server` and `/app/seed`, wired into `docker-compose.yml` (`127.0.0.1:8080`, `mem_limit: 64m`).
- **Gotchas:**
  - `.env` keeps `localhost` for `DATABASE_URL` and `REDIS_ADDR` so host `go run` works, while `docker-compose.yml` overrides those two keys in `account-service.environment` to `postgres:5432` and `redis:6379` for container networking.
  - `go mod tidy` downloads test-only dependencies of upstream libraries (`golang-migrate`, `pgx`, `go-redis`) when updating `go.sum`, so it requires network access outside the sandbox.
- **Commands run and verification output:**
  - `go vet ./...` and `go test -count=1 ./... -v`: all tests passed across `internal/auth` (1.189s), `internal/config` (0.003s), `internal/httpx` (0.004s), and `internal/user` (1.964s).
  - `cp .env.example .env && docker compose up -d --build --wait`: all 3 containers (`postgres`, `redis`, `account-service`) built and reached `Healthy`; startup log showed `version=1, dirty=false, changed=true`.
  - `docker compose exec -T account-service /app/seed` (run twice): first run logged `users_upserted=4, accounts_created=3`; second run logged `users_upserted=4, accounts_created=0`.
  - `curl` checks: `POST /api/v1/auth/login` returned `200` with Bearer JWT; wrong password and unknown email returned identical `401` `INVALID_CREDENTIALS` JSON; `GET /api/v1/auth/me` returned `200` with token and `401` without/garbage token; `GET /healthz` returned `200 {"status":"ok"}`, then `503` with `{"dependencies":{"postgres":"ok","redis":"failed"}}` after `docker compose stop redis`, and `200` again after `docker compose start redis`.
  - `docker stats --no-stream`: `account-service` `16.45MiB / 64MiB`, `postgres` `88.54MiB / 256MiB`, `redis` `10.47MiB / 96MiB`.
  - `docker compose down -v && rm -f .env`.
