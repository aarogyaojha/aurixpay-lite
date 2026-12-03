# Architecture Overview

> **Status:** Draft, updated as the system is built.

**TL;DR:** AurixPay Lite runs PostgreSQL (`account_db` and `notification_db`), Redis, and `account-service` (authentication, health checks, and embedded migrations). Account, beneficiary, transfer, outbox-relay, `notification-service`, Kafka, OpenSearch, and Vue 3 frontend components remain Planned.

## Current vs Planned Components

| Component | Role | Current Status |
| :--- | :--- | :--- |
| PostgreSQL (`postgres:16-alpine`) | Primary relational store (`account_db`, `notification_db`) | Running in `docker-compose.yml`; `account_db` schema migrated |
| Redis (`redis:7-alpine`) | Caching, rate limiting, and session support | Running in `docker-compose.yml`; pinged by `/healthz`; caching Planned |
| `account-service` (Go) | Auth, health checks, accounts, transfers, staff review, outbox relay | `cmd/server`, `cmd/seed`, embedded migrations, `config`, `platform`, `auth`, `httpx`, `user` active; business modules Planned |
| `notification-service` (Go) | Consumes transfer/review events and stores notifications in `notification_db` | Empty folder; implementation Planned |
| Kafka | Event bus between `account-service` outbox relay and consumers | Planned |
| OpenSearch | Full-text search and filtering index for transactions | Planned |
| `frontend` (Vue 3) | Customer dashboard, transfer UI, and staff review queue | Empty folder; implementation Planned |

## System Diagram

```mermaid
flowchart LR
    UI["Vue 3 Frontend (Planned)"] -->|"HTTP / REST"| ACCT["account-service (Go)"]
    ACCT -->|"pgxpool + Migrate"| PG_ACCT[("PostgreSQL: account_db")]
    ACCT -->|"Ping (Cache Planned)"| REDIS[("Redis 7")]
    ACCT -->|"Outbox Relay (Planned)"| KAFKA["Kafka (Planned)"]
    KAFKA -->|"Consume Events"| NOTIF["notification-service (Go, Planned)"]
    NOTIF -->|"SQL (Planned)"| PG_NOTIF[("PostgreSQL: notification_db")]
    KAFKA -->|"Index Events (Planned)"| OS[("OpenSearch (Planned)")]
    ACCT -.->|"Search Queries (Planned)"| OS
```

## `account-service` Layers

`account-service` enforces a strict one-way dependency flow (`handler -> service -> repository`):

- `cmd/server` and `cmd/seed`: Wire environment config, structured JSON `slog` logging, Postgres/Redis clients, embedded migrations, and graceful shutdown.
- `internal/config`: Loads and validates env vars on startup, rejecting invalid ports or `JWT_SECRET` shorter than 32 characters.
- `internal/platform`: Initializes `pgxpool`, `go-redis`, `slog`, and the `golang-migrate` (`iofs` + `pgx/v5`) runner.
- `internal/httpx`: Provides chi v5 router setup, standard JSON error responses, `RequestID`, `Recover`, `AccessLog`, `Authenticate`, `RequireRole`, and `/healthz`.
- `internal/auth`: Handles bcrypt password hashing (`BcryptCost = 12`), constant-time-aligned dummy password checks, and HS256 JWT issuance/parsing.
- `internal/user`: Implements `Handler`, `Service` (depending on `Repository` and `TokenIssuer` interfaces), and `PgxRepository`. Handlers never touch SQL.

## Authentication Flow

1. Client submits `POST /api/v1/auth/login` with `{email, password}`.
2. `user.Handler` validates JSON shape, email format/length, and password presence/72-byte bcrypt limit, returning `400 VALIDATION_FAILED` on invalid input.
3. `user.Service` normalizes email and queries `user.Repository`. If not found, it still executes `auth.VerifyDummyPassword` before returning `401 INVALID_CREDENTIALS`; wrong passwords return the identical `401` body.
4. On valid credentials, `auth.TokenManager` mints an HS256 JWT (`sub`, `role`, `iat`, `exp`, `iss`) returned with `expiresIn` and public user fields.
5. Protected routes (such as `GET /api/v1/auth/me`) run `httpx.Authenticate`, which pins HS256 during parsing and injects `userID` and `role` into `context.Context`. Routes restricted to specific roles chain `httpx.RequireRole(role)`, returning `403 FORBIDDEN` on mismatch.

## Planned Transfer Flow

1. **Request and Validation (Planned):** Authenticated customer submits transfer details to `account-service`.
2. **Atomic Ledger Write (Planned):** Inside one `account_db` transaction, lock sender account (`SELECT ... FOR UPDATE`), deduct balance, insert `transactions` (`completed` or `flagged`), and insert an `outbox_events` row.
3. **Outbox Relay and Consumers (Planned):** Relay polls `idx_outbox_events_unpublished`, publishes to Kafka, and marks `published_at`; `notification-service` writes to `notification_db` and OpenSearch indexes transactions.
