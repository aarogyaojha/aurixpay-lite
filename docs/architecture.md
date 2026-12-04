# Architecture Overview

> **Status:** Draft, updated as the system is built.

**TL;DR:** AurixPay Lite runs PostgreSQL (`account_db` and `notification_db`), Redis, `account-service` (auth, cached dashboard, beneficiaries CRUD, concurrency-safe transfers with outbox writes, paginated history), and a Vue 3 customer SPA (`frontend/`) talking to `/api` through Vite's same-origin dev proxy. Staff workflows, `notification-service`, Kafka, and OpenSearch remain Planned.

## Current vs Planned Components

| Component | Role | Current Status |
| :--- | :--- | :--- |
| PostgreSQL (`postgres:16-alpine`) | Primary relational store (`account_db`, `notification_db`) | Running in `docker-compose.yml`; `account_db` schema migrated |
| Redis (`redis:7-alpine`) | Dashboard cache (`dashboard:{userID}`, 60s TTL) and `/healthz` | Running and integrated for dashboard cache-aside; rate limiting Planned |
| `account-service` (Go) | Auth, dashboard, beneficiaries, transfers, history, staff review, outbox relay | Auth and customer endpoints active; flagging, staff review, and outbox relay Planned |
| `frontend` (Vue 3) | Customer dashboard, beneficiaries, send money, history, login, staff placeholder | Customer views active locally (`npm run dev` on `:5173`); staff screens and search UI Planned |
| `notification-service` (Go) | Consumes transfer/review events and stores notifications in `notification_db` | Empty folder; implementation Planned |
| Kafka | Event bus between `account-service` outbox relay and consumers | Planned |
| OpenSearch | Full-text search and filtering index for transactions | Planned |

## System Diagram

```mermaid
flowchart LR
    UI["Vue 3 Frontend (:5173)"] -->|"Same-origin /api"| PROXY["Vite Dev Proxy"]
    PROXY -->|"HTTP 127.0.0.1:8080"| ACCT["account-service (Go)"]
    ACCT -->|"pgxpool + FOR SHARE/UPDATE + Outbox TX"| PG_ACCT[("PostgreSQL: account_db")]
    ACCT -->|"Cache-Aside / Post-Commit DEL"| REDIS[("Redis 7")]
    ACCT -->|"Outbox Relay (Planned)"| KAFKA["Kafka (Planned)"]
    KAFKA -->|"Consume Events"| NOTIF["notification-service (Go, Planned)"]
    NOTIF -->|"SQL (Planned)"| PG_NOTIF[("PostgreSQL: notification_db")]
    KAFKA -->|"Index Events (Planned)"| OS[("OpenSearch (Planned)")]
    ACCT -.->|"Search Queries (Planned)"| OS
```

## Frontend Structure and Proxy Request Flow

- `src/api/`: Native `fetch` wrapper (`http.ts`) plus resource modules (`auth.ts`, `account.ts`, `beneficiaries.ts`, `transactions.ts`) and TypeScript response interfaces matching backend JSON (`types.ts`).
- `src/stores/auth.ts`: Pinia store persisting `{ token, user }` in `sessionStorage` only.
- `src/router/index.ts`: Guards enforce authentication, guest-only `/login`, and `meta.role` (redirecting `staff` users to `/staff` placeholder).
- `src/utils/money.ts`: Strict string and `BigInt` minor-unit validation, formatting, and balance comparison without floating point.
- `src/components/` & `src/views/`: `AppShell` responsive nav, accessible base controls, and customer views (`/login`, `/dashboard`, `/beneficiaries`, `/send`, `/history`).
- **Request flow:** Views call `api/*` using relative `/api/v1/...` paths -> Vite's `server.proxy` forwards `/api` to `http://127.0.0.1:8080` (same-origin, no CORS needed) -> `http.ts` attaches `Authorization: Bearer <token>`, maps backend error envelopes to `ApiError`, and triggers `onUnauthorized` on authenticated `401` responses to clear `sessionStorage` and redirect to `/login`.

## `account-service` Layers and Transfer Flow

`account-service` enforces `handler -> service -> repository` (`config`, `platform`, `httpx`, `auth`, `money`, `user`, `account`, `beneficiary`, `transaction`):

1. **Request Validation:** Validates `beneficiaryId` (UUID), `amount` (`int64` paisa), and `note` (<= 255 chars), returning `400 VALIDATION_FAILED` on invalid input.
2. **Atomic Transaction (`TxRunner.WithinTx`):** Locks beneficiary first (`SELECT ... FOR SHARE`), locks sender account (`SELECT ... FOR UPDATE`), checks balance (`422 INSUFFICIENT_FUNDS`), debits account, inserts `transactions` (`completed`, copied beneficiary fields, savepoint reference retry), and writes `outbox_events` (`version: 1`).
3. **Cache Strategy:** `GET /api/v1/dashboard` reads Redis `dashboard:{userID}` (60s TTL) with Postgres fallback; `transaction.Service` calls `DEL` only after commit using `context.WithoutCancel(ctx)` with a 2-second timeout.
