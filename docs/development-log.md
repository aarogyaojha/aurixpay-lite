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

## Step 3: Customer Backend in `account-service`

### Summary

Implemented the strict minor-unit `money` parser and customer-scoped `account`, `beneficiary`, and `transaction` modules (`handler -> service -> repository`) under `/api/v1` guarded by `RequireRole("customer")`. Added Redis cache-aside for `/dashboard` with post-commit invalidation, row-locked transfers (`FOR UPDATE`) writing `transactions` and `outbox_events` atomically, paginated transaction history, expanded `cmd/seed`, and a concurrency integration test.

### Details

- **Money parser (`internal/money`):**
  - Parses decimal strings into `int64` paisa without `float64`, enforcing positive values, at most 2 decimals, max `1,000,000.00 NPR`, and rejecting whitespace, signs, and exponent notation.
- **Account dashboard (`internal/account`, `GET /api/v1/dashboard`):**
  - Queries account summary plus the latest 5 transactions (`created_at DESC, id DESC`).
  - Caches under `dashboard:{userID}` (60s TTL); Redis errors log a warning and fall back to Postgres without failing requests.
- **Beneficiaries (`internal/beneficiary`, `GET/POST /api/v1/beneficiaries`, `DELETE /api/v1/beneficiaries/{id}`):**
  - Validates trimmed inputs and 8 to 20 digit account numbers, maps duplicate `(user_id, account_number)` to `409 CONFLICT`, and scopes deletes by `(id, user_id)` returning `404` for both missing and foreign records so IDs cannot be probed.
- **Transfers and history (`internal/transaction`, `POST /api/v1/transfers`, `GET /api/v1/transactions`):**
  - `TxRunner.WithinTx` locks the sender row (`SELECT ... FOR UPDATE`), verifies balance (`422 INSUFFICIENT_FUNDS`), debits the account, inserts a `completed` transaction copying beneficiary fields (savepoint retry up to 3 times on reference collision), and inserts a versioned `transfer.completed` event (`version: 1`) into `outbox_events`.
  - Deletes `dashboard:{userID}` only after transaction commit.
  - Paginated `GET /api/v1/transactions` validates `page >= 1` and `1 <= pageSize <= 50` using parameterized `LIMIT/OFFSET` SQL.
- **Seed and concurrency integration test:**
  - `cmd/seed` idempotently seeds 2 beneficiaries per customer and 8 historical demo transactions for Alice (`ON CONFLICT DO NOTHING`).
  - Added `//go:build integration` test firing 20 concurrent `100.00` transfers against a `1000.00` account.
- **Gotchas:**
  - Inside a PostgreSQL transaction, an `INSERT` unique-violation (`23505`) aborts the entire transaction unless wrapped in a `SAVEPOINT` (`subTx := tx.Begin(ctx)`).
  - In Go tests, `defer pool.Close()` runs before `t.Cleanup(...)`, so closing the pool must live inside `t.Cleanup` so cleanup SQL executes while the pool is still open.
- **Commands run and verification output:**
  - `go vet ./...`, `go vet -tags integration ./...`, and `go test -count=1 ./...` passed across all packages (`account`, `auth`, `beneficiary`, `config`, `httpx`, `money`, `transaction`, `user`).
  - `docker compose up -d --build --wait` and two runs of `docker compose exec -T account-service /app/seed`: run 1 created 3 accounts, 6 beneficiaries, 8 transactions; run 2 created 0 (idempotent).
  - `DATABASE_URL=... go test -tags integration -count=1 ./internal/transaction -run TestTransferConcurrency_Integration -v`: passed in `0.270s` (10 succeeded, 10 failed with insufficient funds, final balance `0.00`, 10 transactions, 10 outbox rows, cleaned up).
  - Live `curl` checks confirmed dashboard cache miss/hit + `redis-cli` TTL `60`, beneficiary create `201` / duplicate `409` / foreign delete `404`, transfer `201` + cache `DEL` + updated balance `48749.50`, insufficient funds `422`, invalid amounts `-5`/`10.999`/`abc` `400`, pagination pages 1 & 2 (`total: 9`), staff token `403`, missing token `401`, and `outbox_events` payload `"version": 1`.
  - `docker stats --no-stream`: `account-service` `17.83MiB / 64MiB`, `postgres` `88.69MiB / 256MiB`, `redis` `40.5MiB / 96MiB`.
  - `docker compose down -v && rm -f .env`.

## Step 3b: Review Fixes in `account-service`

### Summary

Hardened transfer locking order (`beneficiaries FOR SHARE` before `accounts FOR UPDATE`), detached post-commit Redis cache invalidation from request cancellation (`context.WithoutCancel` + 2s timeout), added an integration test verifying history survives beneficiary deletion, tightened `X-Request-Id`, `DecodeJSON`, and `money` leading-zero validation, and hardened the `account-service` Compose container.

### Details

- **Post-commit cache context (`internal/transaction/service.go`):**
  - Switched `s.cache.Delete` to `context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)` so a client disconnecting right after commit cannot abort `DEL`. Added unit test cancelling the request context after commit.
- **Transfer lock order and race (`internal/transaction/repository.go`, `service.go`):**
  - Moved beneficiary lookup first inside `WithinTx` with `SELECT ... FOR SHARE`, then `accounts ... FOR UPDATE`, then balance check. Ensures concurrent beneficiary deletion waits on `FOR SHARE` and unknown beneficiaries return `404` even when balance is low.
- **History after beneficiary deletion (`internal/transaction/transfer_integration_test.go`):**
  - Added `TestHistoryAfterBeneficiaryDeletion_Integration` verifying `ListByUser` returns `BeneficiaryID == nil` with copied recipient name and account number intact.
- **HTTP and input hardening (`internal/httpx`, `internal/money`, `internal/user`):**
  - Restricted incoming `X-Request-Id` to `^[A-Za-z0-9._-]{1,64}$`; verified `cmd/server/main.go` timeouts (`5s`/`10s`/`15s`/`60s`) and `DecodeJSON` `http.MaxBytesReader` (1 MiB) returning explicit `400 VALIDATION_FAILED` errors.
  - Rejected leading zeros in `money` (`007.50`, `00.50`, `01`) while permitting `0.50`, updated `ErrInvalidAmount` wording, and added an explicit 100-char password login test (`400 VALIDATION_FAILED`).
- **Compose hardening (`docker-compose.yml`):**
  - Added `security_opt: no-new-privileges:true`, `cap_drop: [ALL]`, `read_only: true`, and `tmpfs: [/tmp]` to `account-service`.
- **Docs (`docs/decisions.md`, `docs/NOTES.md`, `docs/development-log.md`):**
  - Updated decisions TL;DR, #2, #3, #5, #14, and #17, and recorded JWT role delay, Compose network/env/Redis trade-offs, and cache TTL staleness bounds in `NOTES.md`.
- **Commands run and verification output:**
  - `go vet ./...`, `go vet -tags integration ./...`, and `go test -count=1 ./...` passed across all packages.
  - `docker compose up -d --build --wait`, `/app/seed`, and `go test -tags integration -count=1 ./... -v` passed (`TestTransferConcurrency_Integration` 0.19s, `TestHistoryAfterBeneficiaryDeletion_Integration` 0.10s).
  - Live `curl`: Carol login `200`, unknown beneficiary with low balance `404`, `/healthz` `200`, 100-char password login `400 VALIDATION_FAILED`.
  - `docker compose down -v && rm -f .env`.
