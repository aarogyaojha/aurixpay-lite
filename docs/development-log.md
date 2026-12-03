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
