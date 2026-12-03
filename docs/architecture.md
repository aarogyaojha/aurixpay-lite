# Architecture Overview

> **Status:** Draft, updated as the system is built.

**TL;DR:** AurixPay Lite is designed around two Go microservices (`account-service` and `notification-service`, both Planned), a Vue 3 frontend (Planned), PostgreSQL (`account_db` and `notification_db`), Redis, Kafka (Planned), and OpenSearch (Planned). Only PostgreSQL, Redis, the `account_db` initial schema, and the `account-service` Go module exist today.

## Current vs Planned Components

| Component | Role | Current Status |
| :--- | :--- | :--- |
| PostgreSQL (`postgres:16-alpine`) | Primary relational store (`account_db`, `notification_db`) | Running in `docker-compose.yml`; `account_db` schema defined |
| Redis (`redis:7-alpine`) | Caching, rate limiting, and session/idempotency support | Running in `docker-compose.yml`; service integration Planned |
| `account-service` (Go) | Auth, accounts, beneficiaries, transfers, staff review, outbox relay | `go.mod` and `000001_init` migration exist; Go code Planned |
| `notification-service` (Go) | Consumes transfer/review events and records notifications in `notification_db` | Empty folder; implementation Planned |
| Kafka | Event bus between `account-service` outbox relay and consumers | Planned |
| OpenSearch | Full-text search and filtering index for transactions | Planned |
| `frontend` (Vue 3) | Customer dashboard, transfer UI, and staff review queue | Empty folder; implementation Planned |

## System Diagram (Planned Target Architecture)

```mermaid
flowchart LR
    UI["Vue 3 Frontend (Planned)"] -->|"HTTPS / REST"| ACCT["account-service (Go, Planned)"]
    ACCT -->|"SQL + Outbox TX"| PG_ACCT[("PostgreSQL: account_db")]
    ACCT -->|"Cache / Rate Limit"| REDIS[("Redis 7")]
    ACCT -->|"Outbox Relay (Planned)"| KAFKA["Kafka (Planned)"]
    KAFKA -->|"Consume Events"| NOTIF["notification-service (Go, Planned)"]
    NOTIF -->|"SQL (Planned)"| PG_NOTIF[("PostgreSQL: notification_db")]
    KAFKA -->|"Index Events (Planned)"| OS[("OpenSearch (Planned)")]
    ACCT -.->|"Search Queries (Planned)"| OS
```

## Planned Transfer Flow

1. **Request and Validation (Planned):** An authenticated customer submits a transfer request with an idempotency/reference key, destination beneficiary, amount, and optional note from the Vue 3 frontend to `account-service`.
2. **Atomic Ledger Write (Planned):** Inside a single PostgreSQL transaction on `account_db`:
   - Lock the sender's `accounts` row (`SELECT ... FOR UPDATE`) and verify `balance >= amount`.
   - Deduct `amount` from `accounts.balance` (enforced by `CHECK (balance >= 0)`).
   - Evaluate transfer rules to assign `status` as `completed` or `flagged`, copying `beneficiary_name` and `beneficiary_account_number` onto the new `transactions` row.
   - Insert an event into `outbox_events` with `published_at = NULL`.
3. **Outbox Relay to Kafka (Planned):** A background worker in `account-service` polls `outbox_events` using `idx_outbox_events_unpublished` (`WHERE published_at IS NULL`), publishes events to Kafka, and stamps `published_at`.
4. **Downstream Processing (Planned):** `notification-service` consumes Kafka events and persists notification records in `notification_db`, while transaction events are indexed into OpenSearch for fast search.
5. **Staff Review Flow (Planned):** Staff users review `flagged` transactions (queried via `idx_transactions_status_created_at`), approve them (setting `status = 'approved'`, `reviewed_by`, `reviewed_at`), and record an approval outbox event in the same transaction.
