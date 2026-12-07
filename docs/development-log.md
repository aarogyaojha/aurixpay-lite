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

## Step 4: Vue 3 Frontend for Customer Features

### Summary

Scaffolded the Vue 3 + TypeScript strict + Vite + Pinia + Vue Router + Tailwind CSS v4 frontend in `frontend/` with a same-origin `/api` proxy to `http://127.0.0.1:8080`. Implemented the native `fetch` wrapper, `sessionStorage`-persisted auth store, role-guarded routes, `BigInt` minor-unit money utilities, accessible shared components, and all customer views (`/login`, `/dashboard`, `/beneficiaries`, `/send`, `/history`, and `/staff` placeholder) with Vitest unit and component tests.

### Details

- **Tooling and proxy (`frontend/`):**
  - Scaffolded with `create-vue` (`--ts --router --pinia --vitest --eslint --prettier`), added `@tailwindcss/vite`, configured `strict: true` in `tsconfig.app.json`, and proxied `/api` in `vite.config.ts` to `http://127.0.0.1:8080`.
- **API client, auth store, and router (`src/api/`, `src/stores/auth.ts`, `src/router/index.ts`):**
  - `request()` attaches Bearer tokens, parses `{"error":{"code","message","details"}}` into `ApiError`, triggers `onUnauthorized` on authenticated `401` responses (clearing session and redirecting to `/login` with a session-expired notice), and maps network errors to `NETWORK_ERROR`.
  - Auth store persists `{ token, user }` in `sessionStorage` only; router guards enforce authentication, `guestOnly` on `/login`, and `meta.role` (redirecting `staff` users to `/staff` placeholder).
- **Money utils and views (`src/utils/money.ts`, `src/components/`, `src/views/`):**
  - `toMinorUnits`, `validateAmount`, `formatMoney`, and `exceedsBalance` operate purely on strings and `BigInt` without `Number` or `parseFloat`.
  - Built accessible, mobile-friendly (360px+) shared components (`AppShell`, `BaseButton`, `BaseInput`, `StatusBadge`, `LoadingSkeleton`, `InlineAlert`, `ConfirmDialog`, `ToastContainer`) and customer views (`/login`, `/dashboard`, `/beneficiaries`, `/send`, `/history` synced with URL query params).
- **Gotchas:**
  - `SendMoneyView` originally checked `v-if="balanceHint && !fieldErrors.amount"`, so an earlier submit validation error masked the live balance hint until field errors were cleared via `watch` on input edits.
  - `npm run dev` had to run outside the sandbox so Vite's `/api` proxy could connect to `127.0.0.1:8080`.
  - Chrome remote debugging (`DevToolsActivePort`) was unavailable on the host, so the browser subagent could not capture automated screenshots; live proxy and UI verification were covered via Vitest component tests and `curl` through `http://localhost:5173/api/v1/auth/login`.
- **Commands run and verification output:**
  - `node --version` (`v26.14.0`), `npm --version` (`11.21.3`).
  - `npm run lint` (`oxlint` 0 warnings/errors + `eslint`), `npm run type-check` (`vue-tsc --build`), `npm run test` (6 test files, 52/52 tests passed), `npm run build` (built in 686ms, main `index-*.js` 105.77 kB / gzip 41.20 kB).
  - `cp .env.example .env && docker compose up -d --build --wait`, `/app/seed`, and `npm run dev` in background: `curl -X POST http://localhost:5173/api/v1/auth/login` returned `200` with Alice's JWT.
  - Stopped dev server, ran `docker compose down -v`, and removed `.env`.

## Step 5: Kafka Events, Outbox Relay, and Notification Service

### Summary

Added a bounded Apache Kafka 4.4.0 single-node KRaft broker and idempotent topic initializer to Compose. Implemented the `account-service` franz-go outbox relay with `SKIP LOCKED`, synchronous all-acks production, retry backoff, and graceful cancellation. Added a separately built `notification-service` with embedded migrations, a manual-commit consumer, poison-event DLQ handling, and idempotent audit and notification writes.

### Details

- **Kafka and Compose:**
  - Added `kafka` using pinned `apache/kafka:4.4.0`, KRaft without ZooKeeper, a named `kafka_data` volume, 512 MiB maximum heap, 768 MiB container limit, 24-hour log retention, replication factor one for Kafka internal topics, and auto topic creation disabled.
  - The broker listener is internal at `kafka:9092`; no Kafka port is published to the host. The Compose network uses PLAINTEXT with no authentication for local development only.
  - `kafka-init` waits for broker health and creates `transaction-events` (3 partitions) and `transaction-events.dlq` (1 partition) idempotently. `account-service` has no Kafka `depends_on`, so database-backed transfer writes remain available during broker outages.
- **Account outbox relay:**
  - Added franz-go (`github.com/twmb/franz-go/pkg/kgo`) and runtime options `KAFKA_BROKERS`, `KAFKA_TOPIC` (default `transaction-events`), `OUTBOX_POLL_INTERVAL` (default `500ms`), and `OUTBOX_BATCH_SIZE` (default `100`).
  - `internal/outbox` uses `OutboxStore` and `Publisher` interfaces. In a PostgreSQL transaction it selects unpublished rows by id with `FOR UPDATE SKIP LOCKED`, synchronously publishes records with all acknowledgements and idempotent producer behavior, sets `published_at` only after successful produce, then commits. The key is payload `fromAccountId`; headers are `event_id` and `event_type`.
  - Relay failures are logged and retried with exponential backoff capped at 30 seconds. The relay stops and is awaited on shutdown. At-least-once delivery means a crash between produce and database commit may republish the batch, so consumers must be idempotent. The existing partial index on unpublished outbox rows supports this poll.
  - Account `/healthz` remains independent of Kafka. The account service starts without waiting for a healthy broker and stores transfers in the transactional outbox during broker outages.
- **Notification service:**
  - Added `services/notification-service` as an independent Go module with JSON `slog`, pgxpool, embedded startup migrations, consumer, audit and notification repositories, and a health-only HTTP endpoint on `127.0.0.1:8081`.
  - Its KRaft consumer group is `notification-service`; auto-commit is disabled. Supported version 1 `transfer.completed` events insert `audit_logs` and `notifications` with `ON CONFLICT (source_event_id) DO NOTHING` in one PostgreSQL transaction. The source id is `account-service:{outbox id}`. Offsets commit synchronously only after database commit.
  - Unknown event types log at debug and commit. Malformed records and unsupported versions go to `transaction-events.dlq` with an `error` header, then commit. Transient processing or database failures leave offsets uncommitted and retry with capped backoff. Notification amounts stay strings.
  - `notification_db` migrations create and comment `audit_logs` and `notifications`; the `(user_id, created_at DESC)` index supports a user's newest-first feed. Docker uses a CGO-free multi-stage build, non-root runtime, 64 MiB limit, read-only root, dropped capabilities, and loopback-only host binding.
- **Focused unit tests:**
  - Account relay tests cover ID ordering, publish-before-mark sequencing, produce failure and retry, store failure without duplicate publish within a cycle, and cancellation.
  - Notification tests cover valid events, duplicate delivery, malformed JSON and UUID, unsupported versions, unknown event types, store failure without offset commit, and string-preserving notification formatting.
- **Commands run and verification output:**
  - `cd services/account-service && go vet ./... && go vet -tags integration ./... && go test ./...` -> all commands exited `0`; tests passed in `internal/account`, `auth`, `beneficiary`, `config`, `httpx`, `money`, `outbox`, `transaction`, and `user`. Other packages reported `[no test files]`.
  - `cd services/notification-service && go vet ./... && go test ./...` -> both commands exited `0`; tests passed in `internal/consumer` and `internal/notification`. Other packages reported `[no test files]`.
  - `docker compose config --quiet` -> exited `0`.
  - `cp .env.example .env && docker compose up -d --build --wait` -> both Go images built; `postgres`, `redis`, `kafka`, `account-service`, and `notification-service` reached `healthy`; `kafka-init` exited `0`.
  - `docker compose exec -T account-service /app/seed` -> `{"level":"INFO","msg":"seed completed","users_upserted":4,"accounts_created":3,"beneficiaries_created":6,"transactions_created":8}`.
  - `docker compose ps -a` -> five long-running services healthy; `kafka-init` `Exited (0)`. `kafka-topics.sh --list` -> `__consumer_offsets`, `transaction-events`, `transaction-events.dlq`.
  - `docker stats --no-stream` -> final clean stack: notification-service `11.7MiB / 64MiB`, account-service `15.2MiB / 64MiB`, Postgres `15.68MiB / 256MiB`, Redis `15.67MiB / 96MiB`, Kafka `186.5MiB / 768MiB`. Sum of displayed memory: `244.75 MiB` (about `245 MiB`). The one-shot `kafka-init` container had exited successfully and is not included in `docker stats`.
  - Happy path: Alice login returned a token; `POST /api/v1/transfers` returned `201` with amount `"1250.50"`. After 3 seconds, SQL showed `outbox_events` id `1` published, `audit_logs.source_event_id` and `notifications.source_event_id` as `account-service:1`, and body `NPR 1250.50 sent to Ramesh Adhikari (ref AX20261204R7APDP9R)`. `kafka-consumer-groups.sh --describe --group notification-service` showed lag `0` for all three partitions.
  - Kafka outage: `docker compose stop kafka`; two transfers both returned `201`; account `/healthz` returned `200`; SQL showed exactly two outbox rows with `published_at IS NULL`. After Kafka restart, both became published and total audit and notification rows each increased by two.
  - Redelivery: stopping `notification-service`, resetting `notification-service` offsets to earliest, and starting it again left audit and notification row counts unchanged (`3` before and `3` after in the final outage/replay run). Consumer group lag returned to `0`.
  - Poison record: piped `not-json` to `kafka-console-producer.sh` on `transaction-events`; the DLQ consumer displayed `error:decode event JSON: invalid JSON` and `not-json`. A later transfer returned `201` and both notification tables gained exactly one row.
  - Health checks: `notification-service /healthz` returned `200 {"status":"ok"}` with dependencies available and `503 {"status":"unavailable","dependencies":{"postgres":"ok","kafka":"failed"}}` with Kafka stopped; `account-service /healthz` remained `200`.
  - **Gotcha:** Recreating Kafka while leaving the account producer alive can leave that existing producer with stale topic metadata. The clean-stack verification starts both services after the broker and topic initializer, and a restarted producer recovered the pending outbox batch.
  - Final clean-stack health output: `curl -i http://127.0.0.1:8081/healthz` returned `HTTP/1.1 200 OK` and `{"status":"ok"}`; account `/healthz` returned `200` and `{"status":"ok"}`. `docker compose ps -a` showed all five long-running services `healthy` and `kafka-init` `Exited (0)`. Final group describe showed partition lags `0`, `0`, and `0`.
  - **Cleanup:** `docker compose down -v && rm -f .env` -> removed all six containers, the Compose network, `aurixpay_postgres_data`, `aurixpay_kafka_data`, and the temporary `.env`.

## Step 5b: Kafka Pipeline Review Fixes

### Summary

Bounded each outbox publish to a configurable timeout, preventing broker outages from holding database locks indefinitely. Warmed the dummy bcrypt hash before the account HTTP listener starts. Permanent notification database errors now go to the DLQ, while transient errors remain retryable. The frontend HTTP client now times out after 15 seconds and maps successful non-JSON responses to `INVALID_RESPONSE`.

### Details

- **Outbox publish timeout:** Added `OUTBOX_PUBLISH_TIMEOUT` with a 10-second default. The relay uses a per-publish context deadline, and franz-go's record delivery and produce request timeouts match it. A timeout rolls back the batch and applies existing exponential backoff. A fake blocking publisher test confirms no rows are marked, then confirms a later cycle publishes the same rows in ID order.
- **Authentication warmup:** `auth.WarmDummyHash()` warms the existing sync-once bcrypt hash before the listener starts. Its test verifies idempotence and cost 12. The password length comment now explains that bcrypt uses the first 72 bytes and longer inputs are rejected with HTTP 400.
- **Permanent consumer errors:** SQLSTATE classes 22 and 23 from `Store.Save` are published to the DLQ and committed only after DLQ production succeeds. Other errors remain uncommitted for retry. Tests cover permanent errors, transient errors, and failed DLQ production.
- **Frontend HTTP behavior:** Combines the 15-second timeout signal with a caller-provided signal. Timeout errors retain the `NETWORK_ERROR` code and requested user message. A successful response with invalid JSON throws `ApiError` with code `INVALID_RESPONSE`.
- **Documentation:** Added the single-relay ordering limitation, malformed outbox row behavior, unbounded transient retry limitation, and the frontend-only role routing clarification to NOTES. Added decisions for publish timeout and permanent database error dead-lettering. README documents the HTTP client behavior.
- **Go verification output:**
  - `cd services/account-service && go vet ./... && go test ./... && go vet -tags integration ./...` exited `0`; both vet commands were silent. Test output:
    ```text
    ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/cmd/seed	[no test files]
    ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/cmd/server	[no test files]
    ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/account	(cached)
    ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth	(cached)
    ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/beneficiary	(cached)
    ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/config	(cached)
    ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx	(cached)
    ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money	(cached)
    ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/outbox	(cached)
    ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/platform	[no test files]
    ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/transaction	(cached)
    ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/user	(cached)
    ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/migrations	[no test files]
    ```
  - `cd services/notification-service && go vet ./... && go test ./...` exited `0`; vet was silent. Test output:
    ```text
    ?   	github.com/aarogyaojha/aurixpay-lite/services/notification-service/cmd/server	[no test files]
    ?   	github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/audit	[no test files]
    ?   	github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/config	[no test files]
    ok  	github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/consumer	(cached)
    ?   	github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/httpx	[no test files]
    ok  	github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/notification	(cached)
    ?   	github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/platform	[no test files]
    ?   	github.com/aarogyaojha/aurixpay-lite/services/notification-service/migrations	[no test files]
    ```
- **Frontend verification output:**
  - `cd frontend && npm run lint` exited `0`:
    ```text
    > frontend@0.0.0 lint
    > run-s "lint:*"
    > frontend@0.0.0 lint:oxlint
    > oxlint . --fix
    > frontend@0.0.0 lint:eslint
    > eslint . --fix --cache
    ```
  - `cd frontend && npm run type-check` exited `0`:
    ```text
    > frontend@0.0.0 type-check
    > vue-tsc --build
    ```
  - `cd frontend && npm run test` exited `0`: `Test Files 6 passed (6)` and `Tests 54 passed (54)`.
  - `cd frontend && npm run build` exited `0`: `65 modules transformed`; Vite reported `built in 1.03s`.
- **Compose verification limitation:** `cp .env.example .env && docker compose up -d --build --wait` did not complete because the build container could not resolve the Go module proxy:
  ```text
  go: github.com/cespare/xxhash/v2@v2.3.0: Get "https://proxy.golang.org/github.com/cespare/xxhash/v2/@v/v2.3.0.mod": dial tcp: lookup proxy.golang.org on 192.168.65.7:53: read udp 172.17.0.3:48746->192.168.65.7:53: i/o timeout
  ```
  Retrying `docker buildx build --network host` also could not fetch Alpine package indexes (`temporary error`), so the Docker-backed transfer, outage, database, and Kafka recovery checks could not be run. `docker compose ps -a` showed no containers. Cleanup ran `docker compose down -v; rm -f .env` successfully.

## Step 5c: Enforce the Outbox Publish Deadline

### Summary

Replaced the context-only publish bound with a relay-owned timer so the database transaction returns even if `Publisher.Publish` ignores cancellation. The relay passes its parent context to the publisher goroutine and tracks one pending call to avoid stacking abandoned publishes. A late successful publish can be followed by one retry of its rolled-back batch, preserving at-least-once delivery and requiring idempotent consumers.

### Details

- **Failed live drill:** The previously reported Kafka outage run with a 10-second publish timeout left the account database transaction open at ages of 25 and 45 seconds, with no `outbox relay cycle failed` log. The relay called `Publish` inline and depended on its context behavior, so the transaction could not reach rollback while that call remained blocked.
- **Relay change:** The relay starts `Publish` in a goroutine and reads from a buffered result channel or a timer. The timer returns the `ErrPublishTimeout` sentinel independently of the Kafka client's context handling, causing the callback to return and the transaction to roll back. The publisher receives the relay's parent context, so service cancellation still reaches it. The relay retains one pending channel; cycles while that call is still running fail with `previous publish still pending` and use the existing backoff. Once it finishes, the rolled-back rows are selected and published again. That late completion can result in a duplicate batch, so consumers remain idempotent.
- **Tests:** Kept the context-aware publish cancellation test and added a context-ignoring publisher blocked on a channel. It verifies `ErrPublishTimeout`, no published marks, no second call while pending, and a later retry of the same rows in ID order.
- **Account-service verification:** `cd services/account-service && go vet ./... && go test ./...` exited `0`; vet produced no output. Test output:
  ```text
  ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/cmd/seed	[no test files]
  ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/cmd/server	[no test files]
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/account	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/beneficiary	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/config	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/outbox	0.084s
  ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/platform	[no test files]
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/transaction	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/user	(cached)
  ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/migrations	[no test files]
  ```
- **Race check:** `cd services/account-service && go test -race ./internal/outbox` exited `0`:
  ```text
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/outbox	1.093s
  ```
- **Compose and normal transfer:** `docker compose up -d --build --wait` exited `0`. Account-service, notification-service, Postgres, Redis, and Kafka were healthy; `kafka-init` exited `0`. The seed command exited `0` and reported `transactions_created:0` because the existing development database already had seed history. Alice's normal `1.25` transfer returned `HTTP 201`; outbox id `3` was published and the audit count rose from the pre-test baseline `2` to `3`.
- **Kafka outage:** `docker compose stop kafka` succeeded. The outage transfer also returned `HTTP 201`; outbox id `4` remained pending. At about 15 seconds and about 30 seconds after the stop, the idle-in-transaction query returned `(0 rows)`. Relay logs around 25 seconds included:
  ```text
  {"time":"2026-12-04T09:22:32.304524023Z","level":"ERROR","msg":"outbox relay cycle failed","error":"publish events: outbox publish timed out after 10s","retry_in":500000000}
  {"time":"2026-12-04T09:22:32.805281191Z","level":"ERROR","msg":"outbox relay cycle failed","error":"previous publish still pending","retry_in":1000000000}
  {"time":"2026-12-04T09:22:33.805463722Z","level":"ERROR","msg":"outbox relay cycle failed","error":"previous publish still pending","retry_in":2000000000}
  {"time":"2026-12-04T09:22:35.805878977Z","level":"ERROR","msg":"outbox relay cycle failed","error":"previous publish still pending","retry_in":4000000000}
  {"time":"2026-12-04T09:22:39.80665937Z","level":"ERROR","msg":"outbox relay cycle failed","error":"previous publish still pending","retry_in":8000000000}
  {"time":"2026-12-04T09:22:47.806896735Z","level":"ERROR","msg":"outbox relay cycle failed","error":"previous publish still pending","retry_in":16000000000}
  ```
- **Recovery:** `docker compose start kafka` succeeded. After 40 seconds, SQL showed `unpublished = 0`, outbox ids `4`, `3`, and `2` were published, and `audit_logs` had `4` rows (two pre-existing plus the two transfers from this drill). `kafka-consumer-groups.sh --describe --group notification-service` showed lag `0` on its active partition.
- **Cleanup:** `docker compose down -v` and removal of the temporary `.env` were run after verification.

## Step 6a: OpenSearch Transaction Indexing Pipeline

### Summary

Added a local OpenSearch 3.10.1 single node and a strict immutable transaction index.
The account service now consumes Kafka events in bounded batches and retries OpenSearch failures without affecting transfer health.
Added a keyset-paged reindex command and a one-shot Compose seed and reindex job.
No new Go dependency was added, and the frontend was not changed.

### Details

- **OpenSearch and client:** Pinned `opensearchproject/opensearch:3.10.1`, which was the current stable tag checked for this step. It runs with a 512 MiB heap and 1 GiB memory limit, disables security for local development, and binds port 9200 to loopback. Used a standard-library `net/http` client with a 5-second timeout because the required endpoints and bulk protocol fit in a small client and add no dependency.
- **Index and consumers:** `transactions-v1` has strict mappings, one shard, zero replicas, and immutable transaction fields only. Amount remains a decimal string in Go and is written as the original JSON string. The transaction ID is the document `_id`; status is excluded. The `search-indexer` group starts at the earliest retained event, polls up to 100 records with a 500 ms fetch wait, commits only after successful bulk indexing or DLQ publication, and retries transient failures.
- **Indexer live-drill fix:** The first live transfer was published but not indexed because the consumer polled again while `BlockRebalanceOnPoll` still held the rebalance for the previous fetch. The consumer now finishes each bounded poll before allowing the rebalance. After rebuilding, the existing transfer was indexed as `_id=63d6ce5b-4f12-4723-b420-8382c48c427a`; the count changed from 8 to 9 and the group offset reached the log end.
- **Reindex and startup:** `cmd/reindex` reads transactions joined to accounts in ordered UUID keyset batches of 500 and uses the same index client and `_id`. The Compose `seed` job ran `/app/seed` and `/app/reindex`; its logs reported 8 demo transactions created and `transaction reindex completed`.
- **Pre-start memory check:**
  ```text
  $ free -h
                 total        used        free      shared  buff/cache   available
  Mem:           7.4Gi       7.3Gi       171Mi       986Mi       1.4Gi       124Mi
  Swap:           11Gi       7.9Gi       3.6Gi
  ```
- **Go verification:** Ran serialized in a Go 1.27 Alpine container with `GOMAXPROCS=1`, `GOGC=25`, and `GOMEMLIMIT=1GiB` to limit compiler memory:
  ```text
  $ go vet -p 1 ./...
  $ go test -p 1 ./...
  ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/cmd/reindex	[no test files]
  ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/cmd/seed	[no test files]
  ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/cmd/server	[no test files]
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/account	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/beneficiary	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/config	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/indexer	0.061s
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/outbox	(cached)
  ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/platform	[no test files]
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/reindex	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/search	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/transaction	(cached)
  ok  	github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/user	(cached)
  ?   	github.com/aarogyaojha/aurixpay-lite/services/account-service/migrations	[no test files]
  $ go vet -p 1 -tags integration ./...
  ```
  Both vet commands exited 0 with no output. The first compilation attempt was killed under host memory pressure; the serialized, memory-limited run above passed.
- **Compose and memory:** `docker compose up -d --build --wait` exited 0. `docker compose ps -a` showed all long-running containers healthy, `kafka-init` exited 0, and `seed` exited 0. `docker stats --no-stream --all` measured about 1,004 MiB total across all containers, including the two exited one-shot jobs; OpenSearch used 829.4 MiB at that sample. OpenSearch also reached 887.7 MiB during startup, below its 1 GiB limit. The earlier attempts that were OOM-killed under higher host memory pressure are recorded in `NOTES.md`.
- **Mapping and seed verification:**
  ```text
  $ curl -fsS http://127.0.0.1:9200/_cluster/health
  {"cluster_name":"docker-cluster","status":"green","timed_out":false,"number_of_nodes":1,"number_of_data_nodes":1,"discovered_master":true,"discovered_cluster_manager":true,"active_primary_shards":2,"active_shards":2,"relocating_shards":0,"initializing_shards":0,"unassigned_shards":0,"delayed_unassigned_shards":0,"number_of_pending_tasks":0,"number_of_in_flight_fetch":0,"task_max_waiting_in_queue_millis":0,"active_shards_percent_as_number":100.0}
  $ curl -fsS http://127.0.0.1:9200/transactions-v1/_count
  {"count":8,"_shards":{"total":1,"successful":1,"skipped":0,"failed":0}}
  ```
  The mapping response showed `dynamic: strict`, the required immutable fields, and no `status`; `_search?size=1` returned a seeded document with amount `"3500.00"`.
- **Transfer and recovery:** Alice's login returned 200 and a transfer returned 201. The outbox query returned `1|t`; after the indexer fix the index count was 9, the document existed under the transaction ID, and `search-indexer` had current offset 1 and lag 0. With OpenSearch stopped, another transfer returned 201 and `/healthz` returned 200. After restarting OpenSearch, capped retry backoff delayed catch-up beyond the first 40-second check; the next retry indexed the transfer, bringing the count to 10 and lag to 0 without restarting `account-service`.
- **Poison event and replay:** Produced `not-json` to `transaction-events`. The DLQ consumer read exactly two copies, each with `error:decode event JSON: invalid JSON`, one from each consumer group. A later Alice transfer returned 201, bringing the index count to 11 with both consumer groups at lag 0. Stopped `account-service`, reset `search-indexer` to earliest, restarted it, and verified the index remained at 11 documents with lag 0.
- **Cleanup:** `docker compose down -v` and removal of the temporary `.env` were run after verification.

## Step 6b: Customer Transaction Search

### Summary
- Reduced OpenSearch heap in `docker-compose.yml` to `-Xms384m -Xmx384m` while keeping `mem_limit: 1g`.
- Added `services/account-service/internal/txsearch` with structured OpenSearch query building, PostgreSQL hydration preserving OpenSearch order and enforcing `a.user_id = caller`, and parameterized PostgreSQL fallback search with `EscapeLike`.
- Wired `GET /api/v1/transactions?q=...` (customer role only, trimmed max 100 chars, 10,000 window cap, `X-Search-Backend` header) and `SEARCH_TIMEOUT` config (default `2s`).
- Updated `frontend/src/api/transactions.ts` and `frontend/src/views/HistoryView.vue` with a labelled search input, 300ms debounce, clear button, `Searching...` state, URL query sync, page reset on query change, and empty search state.

### Verification Output
- Go: `go vet ./...`, `go test ./...`, and `go vet -tags integration ./...` passed (including `internal/txsearch` and `internal/transaction` tests).
- Frontend: `npm run lint`, `npm run type-check`, `npm test -- --run` (7 files, 57 tests), and `npm run build` passed.
- Full-stack (`/tmp/verify6b.sh`): Blocked because no Docker daemon is running (`unix:///var/run/docker.sock` and `unix:///home/aarogya-ojha/.docker/desktop/docker.sock` do not exist).

## Step 7: Staff Transaction Review

### Summary
- Added `services/account-service/internal/staff` (`model.go`, `repository.go`, `service.go`, `handler.go`) with `GET /api/v1/staff/transactions` (parameterized dynamic filters for `status`, `from`/`to` UTC dates, `minAmount`/`maxAmount`, and pagination) and `PATCH /api/v1/staff/transactions/{id}/status` (`flagged` or `approved`, `FOR UPDATE` row lock, `409 CONFLICT` on no-op, post-commit `dashboard:{ownerID}` cache invalidation).
- Updated `services/account-service/cmd/seed/main.go` so Alice's seeded history includes `flagged` and `approved` rows alongside `completed` rows.
- Replaced `StaffPlaceholderView` with `frontend/src/views/StaffTransactionsView.vue` at `/staff/transactions`, added `frontend/src/api/staff.ts`, updated `AppShell.vue` navigation for staff vs customer roles, and added Vitest coverage.

### Verification Output
- Go: `go vet ./...`, `go test ./...`, and `go vet -tags integration ./...` passed (including `internal/staff` repository, service, and handler tests).
- Frontend: `npm run lint`, `npm run type-check`, `npm test -- --run` (8 files, 61 tests), and `npm run build` passed.
- Full-stack (`/tmp/verify7.sh`):
  - `staff list unfiltered | HTTP/1.1 200 OK | total=8 items=8`
  - `staff list status=flagged | HTTP/1.1 200 OK | total=2 items=2`
  - `staff list date range | HTTP/1.1 200 OK | total=7 items=7`
  - `staff list amount range | HTTP/1.1 200 OK | total=6 items=6`
  - `staff list bad range | HTTP/1.1 400 Bad Request | error=VALIDATION_FAILED`
  - `alice dashboard before | HTTP/1.1 200 OK | recent0_status=completed`
  - `staff patch flagged | HTTP/1.1 200 OK | id=bda598e4-5f8c-4844-8ad5-6305b95ad5f7 status=flagged`
  - `staff patch flagged again | HTTP/1.1 409 Conflict | error=CONFLICT`
  - `staff patch unknown id | HTTP/1.1 404 Not Found | error=NOT_FOUND`
  - `alice dashboard after | HTTP/1.1 200 OK | recent0_status=flagged`
  - `alice on staff list | HTTP/1.1 403 Forbidden | error=FORBIDDEN`
  - `bob on staff list | HTTP/1.1 403 Forbidden | error=FORBIDDEN`
  - `no token on staff list | HTTP/1.1 401 Unauthorized | error=UNAUTHORIZED`

## Step 8: HTTPS Edge and Frontend Container

### Summary

- Added a multi-stage frontend image and Caddy HTTPS edge on `127.0.0.1:8443`, with SPA fallback, `/api/*` proxying, gzip, and the requested response security headers.
- Caddy uses its internal CA for runtime-generated local certificates. No local HTTP redirect or HSTS is configured. The existing loopback development ports remain published.
- The first startup attempt failed with `cap_drop: ALL` (`exec /usr/bin/caddy: operation not permitted`). Removed that setting from `web` only; Caddy then started and passed its healthcheck.
- Updated the quick start with a single Compose command, local HTTPS instructions, and seeded demo logins.

### Verification

```text
web: Up (healthy), 127.0.0.1:8443->8443/tcp
HTTPS root: 200 2
HTTPS history: 200 2
content-security-policy: default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'
referrer-policy: no-referrer
x-content-type-options: nosniff
x-frame-options: DENY
HTTPS login: status=200 role=customer
Plain HTTP: status=400
issuer=CN=Caddy Local Authority - ECC Intermediate
web memory: 11.91MiB / 64MiB
```
