# Architecture Overview

> **Status:** Draft, updated as the system is built.

**TL;DR:** AurixPay Lite runs PostgreSQL (`account_db` and `notification_db`), Redis, and `account-service` (auth, cached dashboard, beneficiaries CRUD, concurrency-safe transfers with outbox writes, and paginated history). Staff review/flagging, `notification-service`, Kafka, OpenSearch, and the Vue 3 frontend remain Planned.

## Current vs Planned Components

| Component | Role | Current Status |
| :--- | :--- | :--- |
| PostgreSQL (`postgres:16-alpine`) | Primary relational store (`account_db`, `notification_db`) | Running in `docker-compose.yml`; `account_db` schema migrated |
| Redis (`redis:7-alpine`) | Dashboard cache (`dashboard:{userID}`, 60s TTL) and `/healthz` | Running and integrated for dashboard cache-aside; rate limiting Planned |
| `account-service` (Go) | Auth, dashboard, beneficiaries, transfers, history, staff review, outbox relay | Auth and customer endpoints active; flagging, staff review, and outbox relay Planned |
| `notification-service` (Go) | Consumes transfer/review events and stores notifications in `notification_db` | Empty folder; implementation Planned |
| Kafka | Event bus between `account-service` outbox relay and consumers | Planned |
| OpenSearch | Full-text search and filtering index for transactions | Planned |
| `frontend` (Vue 3) | Customer dashboard, transfer UI, and staff review queue | Empty folder; implementation Planned |

## System Diagram

```mermaid
flowchart LR
    UI["Vue 3 Frontend (Planned)"] -->|"HTTP / REST"| ACCT["account-service (Go)"]
    ACCT -->|"pgxpool + FOR UPDATE + Outbox TX"| PG_ACCT[("PostgreSQL: account_db")]
    ACCT -->|"Cache-Aside / Post-Commit DEL"| REDIS[("Redis 7")]
    ACCT -->|"Outbox Relay (Planned)"| KAFKA["Kafka (Planned)"]
    KAFKA -->|"Consume Events"| NOTIF["notification-service (Go, Planned)"]
    NOTIF -->|"SQL (Planned)"| PG_NOTIF[("PostgreSQL: notification_db")]
    KAFKA -->|"Index Events (Planned)"| OS[("OpenSearch (Planned)")]
    ACCT -.->|"Search Queries (Planned)"| OS
```

## `account-service` Layers

`account-service` enforces `handler -> service -> repository` with interface boundaries for unit testing:

- `internal/config` & `internal/platform`: Env validation, `pgxpool`, `go-redis`, `slog` JSON logs, embedded `golang-migrate` startup runner.
- `internal/httpx` & `internal/auth`: Chi router, canonical JSON errors, `RequestID`, `Recover`, `AccessLog`, `Authenticate`, `RequireRole`, bcrypt (`cost 12`), and HS256 JWT.
- `internal/money`: Strict decimal-string to `int64` paisa parser (`<= 1,000,000.00 NPR`, no `float64`).
- `internal/user`: Login (`POST /api/v1/auth/login`) and current user (`GET /api/v1/auth/me`).
- `internal/account`: Cached customer dashboard (`GET /api/v1/dashboard`).
- `internal/beneficiary`: Scoped recipient CRUD (`GET`, `POST`, `DELETE /api/v1/beneficiaries`).
- `internal/transaction`: Atomic transfers (`POST /api/v1/transfers`) and paginated history (`GET /api/v1/transactions`).

## Transfer Flow and Cache Strategy

1. **Request Validation:** `transaction.Handler` validates `beneficiaryId` (UUID), `amount` via `money.ParseTransferAmount` (`int64` paisa), and optional `note` (<= 255 chars), returning `400 VALIDATION_FAILED` on invalid input.
2. **Atomic Database Transaction (`TxRunner.WithinTx`):**
   - `SELECT id, balance, currency FROM accounts WHERE user_id = $1 FOR UPDATE` acquires a row lock to serialize concurrent transfers from the same account and prevent overdrafts.
   - Verify balance >= amount (`422 INSUFFICIENT_FUNDS` if low) and confirm `beneficiaryId` belongs to the caller (`404 NOT_FOUND` otherwise).
   - `UPDATE accounts SET balance = balance - $1, updated_at = NOW()` debits the account.
   - `INSERT INTO transactions` (`status = 'completed'`, copying `beneficiary_name` and `beneficiary_account_number`, generating `"AX" + yyyymmdd + 8 alphanumerics`) inside a savepoint, retrying up to 3 times on unique-reference collisions.
   - `INSERT INTO outbox_events` (`event_type = 'transfer.completed'`, JSONB payload with `"version": 1`) commits atomically with the ledger write.
3. **Cache Strategy (Cache-Aside + Post-Commit `DEL`):**
   - `GET /api/v1/dashboard` checks Redis `dashboard:{userID}` (60s TTL). Any Redis read/write error logs a warning and falls back to Postgres so cache failures never break requests.
   - `transaction.Service` calls `DEL dashboard:{userID}` **only after `WithinTx` commits**, preventing concurrent dashboard reads from repopulating Redis with stale pre-commit balances.
4. **Planned Extensions:** Transfer rule flagging, staff review (`status = 'approved'`), outbox relay to Kafka, `notification-service`, and OpenSearch indexing are Planned.
