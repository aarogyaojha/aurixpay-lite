# Architecture

**TL;DR:** A Vue 3 app behind a Caddy HTTPS edge talks to `account-service` (Go), which owns accounts, transfers, search and staff review in PostgreSQL. Every completed transfer writes an outbox row in the same database transaction. A relay publishes it to Kafka, where `notification-service` (Go) writes audit logs and notifications and an indexer keeps OpenSearch in sync. Delivery is at least once and every consumer is idempotent.

## System diagram

```mermaid
flowchart LR
    U["Browser"] -->|"HTTPS :8443"| W["web: Caddy + Vue SPA"]
    W -->|"/api/*"| A["account-service (Go)"]
    A --> PG[("PostgreSQL: account_db")]
    A --> R[("Redis: dashboard cache")]
    A <-->|"index writes and search"| OS[("OpenSearch")]
    A -->|"outbox relay"| K{{"Kafka: transaction-events"}}
    K -->|"notification-service group"| N["notification-service (Go)"]
    K -->|"search-indexer group"| A
    N --> NDB[("PostgreSQL: notification_db")]
    K -.->|"poison records"| D["transaction-events.dlq"]
```

| Component | Role |
| :--- | :--- |
| `web` (Caddy) | Serves the SPA, proxies `/api/*`, terminates local HTTPS (internal CA), sets security headers. The only intended entry point (`https://localhost:8443`). |
| `account-service` | Auth (JWT), customer endpoints, transfers, staff review, search API, outbox relay and search indexer. |
| `notification-service` | Consumes transfer events, writes `audit_logs` and `notifications` to its own database. |
| PostgreSQL | One container, two databases (`account_db`, `notification_db`), each owned by one service. |
| Redis | Per-user dashboard cache (60 s TTL). |
| Kafka | Single-node KRaft broker, topic `transaction-events` (3 partitions) and `transaction-events.dlq`. |
| OpenSearch | Single-node index `transactions-v1` used for customer search. |

## Money transfer data flow

```mermaid
sequenceDiagram
    participant C as Customer
    participant A as account-service
    participant P as PostgreSQL
    participant R as Redis
    participant K as Kafka
    participant N as notification-service
    participant S as OpenSearch
    C->>A: POST /api/v1/transfers (JWT)
    A->>P: BEGIN
    A->>P: SELECT beneficiary FOR SHARE
    A->>P: SELECT sender account FOR UPDATE
    A->>P: check balance, UPDATE balance
    A->>P: INSERT transaction and outbox event
    A->>P: COMMIT
    A->>R: DEL dashboard cache key
    A-->>C: 201 Created
    Note over A,S: asynchronous, at least once
    A->>K: relay publishes outbox rows, then marks them published
    K->>N: write audit log and notification, then commit offset
    K->>S: indexer bulk writes (document id = transaction id)
```

1. **Validation.** The amount is a decimal string parsed into integer paisa (no floats): positive, at most 2 decimals, at most 1,000,000.00.
2. **One database transaction.** The beneficiary row is locked `FOR SHARE` (a concurrent delete waits), then the sender account `FOR UPDATE`. The row lock serializes concurrent transfers, so the balance read after the lock is current and overdraft is impossible. A concurrency test sends 20 parallel transfers of 100.00 from a 1000.00 balance and asserts exactly 10 succeed.
3. **Outbox.** The `transfer.completed` event (versioned JSON payload) is inserted in the same transaction. If the transaction rolls back, no event exists. If Kafka is down, transfers still succeed and events wait in the table.
4. **Relay.** Polls every 500 ms, selects unpublished rows `FOR UPDATE SKIP LOCKED` in id order, produces synchronously with `acks=all` and an idempotent producer, and sets `published_at` only after Kafka acknowledges. A hard 10 s deadline keeps the database transaction from staying open during an outage. A crash between produce and commit republishes the batch, which is why consumers must be idempotent.
5. **Consumers.** `notification-service` writes the audit log and notification in one database transaction (`source_event_id` is unique, inserts use `ON CONFLICT DO NOTHING`), then commits the Kafka offset. The indexer bulk-writes to OpenSearch using the transaction id as the document id, so redelivery overwrites. Malformed or unsupported events go to the DLQ and are committed so they cannot block a partition. Transient errors retry with capped backoff.
6. **Cache.** The dashboard cache key is deleted after commit (detached context, short timeout). A failure to delete only logs a warning. A reader that loaded data just before the commit can still re-cache a stale value, bounded by the 60 s TTL.

## Search

Customer search (`GET /api/v1/transactions?q=`) is search then hydrate:

1. OpenSearch returns matching transaction ids. The request is built from Go maps (never `query_string`), always filtered by the caller's `userId`, and matches beneficiary name (prefix), reference and, for numeric input, amount.
2. The rows are loaded from PostgreSQL filtered to the caller's account, in OpenSearch order. Status is therefore always current and authorization never rests on the index.
3. If OpenSearch errors or exceeds `SEARCH_TIMEOUT` (2 s), the service logs a warning and runs a PostgreSQL search with the same filters. The `X-Search-Backend` response header reports which backend answered.

**How the index is kept in sync.** Only fields that never change after insert are indexed (id, user, reference, beneficiary name and account number, amount, date), so staff status changes need no re-index. Live changes arrive through the outbox, Kafka and the `search-indexer` consumer group. The `/app/reindex` command rebuilds the index from PostgreSQL in keyset batches of 500 and is the safety net for gaps and for the demo seed data, which is inserted directly. A one-shot `seed` service runs seed and reindex on `docker compose up`.

## Database schema (`account_db`)

```mermaid
erDiagram
    users ||--o| accounts : owns
    users ||--o{ beneficiaries : saves
    accounts ||--o{ transactions : sends
    beneficiaries |o--o{ transactions : "referenced by"
    users |o--o{ transactions : "reviews"
    users {
        uuid id PK
        text email UK
        text password_hash
        text role "customer or staff"
    }
    accounts {
        uuid id PK
        uuid user_id UK
        text account_number UK
        numeric balance "CHECK balance >= 0"
        text currency
    }
    beneficiaries {
        uuid id PK
        uuid user_id FK
        text account_number "unique per user"
        text bank_name
    }
    transactions {
        uuid id PK
        text reference UK
        uuid from_account_id FK
        uuid beneficiary_id "nullable, SET NULL on delete"
        text beneficiary_name "copied at transfer time"
        numeric amount "CHECK amount > 0"
        text status "completed, flagged or approved"
        uuid reviewed_by FK
        timestamptz reviewed_at
        timestamptz created_at
    }
    outbox_events {
        bigint id PK
        text event_type
        jsonb payload
        timestamptz published_at "null until published"
    }
```

| Index | Reason |
| :--- | :--- |
| `transactions (from_account_id, created_at DESC)` | Dashboard and history: newest transactions of one account. |
| `transactions (status, created_at DESC)` | Staff list filtered by status and date. |
| `outbox_events (id) WHERE published_at IS NULL` | Partial index: the relay only reads the small unpublished set. |
| `notifications (user_id, created_at DESC)` (`notification_db`) | A user's notifications, newest first. |

`notification_db` holds `audit_logs` and `notifications`, both with a unique `source_event_id` that makes redelivery harmless. The beneficiary name and account number are copied onto each transaction so history survives beneficiary deletion and the search index needs no join. Money is `NUMERIC(14,2)`, never a float. Migrations are embedded in each service and run on startup.

## Security

- **Authentication:** bcrypt (cost 12) password hashes; HS256 JWT with the algorithm pinned on parse and issuer, expiry and issued-at enforced. Wrong email and wrong password return the same error, and an unknown email still runs a dummy bcrypt compare to hide timing differences.
- **Authorization:** `customer` and `staff` roles enforced by middleware on every route. Other users' resources return 404 so ids cannot be probed. Customer data is always filtered by the caller's account.
- **Input handling:** parameterized SQL everywhere (the staff filter builder appends fixed fragments with positional parameters), strict money parser, 1 MiB body limit, server timeouts.
- **Transport and browser:** HTTPS through Caddy with a self-signed local certificate, plus CSP, `X-Frame-Options`, `nosniff` and `Referrer-Policy` headers.
- **Secrets and containers:** no secrets in git (only `.env.example`); Go services run as non-root with `no-new-privileges`, dropped capabilities and a read-only filesystem.

## Why this approach

- **Outbox instead of publishing inside the request:** the database commit and the event can never disagree, and a Kafka outage does not stop transfers.
- **Kafka plus idempotent consumers:** services stay decoupled, and replay or redelivery is safe by construction.
- **Search then hydrate:** OpenSearch gives fast prefix search, while PostgreSQL stays the source of truth for status and access control. The PostgreSQL fallback keeps search working if OpenSearch is unavailable.
- **Row lock instead of optimistic retries:** simple, correct for single-row contention, and easy to prove with the concurrency test.
- **One PostgreSQL container, two databases:** keeps each service's data separate while fitting an 8 GB laptop. Every container has a memory limit, and the whole stack measured about 1 GiB at rest.
- **Caddy as same-origin edge:** one HTTPS origin for the SPA and the API, so no CORS configuration.

More detail: `docs/decisions.md` (decision log), `docs/NOTES.md` (assumptions and limitations), `docs/openapi.yaml` (API), `docs/development-log.md` (build history).