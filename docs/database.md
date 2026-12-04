# Database Reference

**TL;DR:** One `postgres:16-alpine` instance hosts `account_db` and `notification_db`. The account schema stores users, accounts, beneficiaries, transactions, and transactional outbox events; the notification schema stores idempotent audit and notification records.

## Databases

| Database | Purpose | Status |
| :--- | :--- | :--- |
| `account_db` | Users, accounts, beneficiaries, transactions, and outbox events | Active (`services/account-service/migrations/000001_init.up.sql`) |
| `notification_db` | Audit records and user notifications written by `notification-service` | Active via embedded `000001_init` migration |

## Entity Relationship Diagram (`account_db`)

```mermaid
erDiagram
    users ||--o| accounts : owns
    users ||--o{ beneficiaries : saves
    users ||--o{ transactions : reviews
    accounts ||--o{ transactions : sends_from
    beneficiaries ||--o{ transactions : referenced_by

    users {
        uuid id PK
        text email UK
        text full_name
        text password_hash
        text role
        timestamptz created_at
    }

    accounts {
        uuid id PK
        uuid user_id UK,FK
        text account_number UK
        numeric balance
        varchar currency
        timestamptz updated_at
    }

    beneficiaries {
        uuid id PK
        uuid user_id FK
        text name
        text account_number
        text bank_name
        timestamptz created_at
    }

    transactions {
        uuid id PK
        text reference UK
        uuid from_account_id FK
        uuid beneficiary_id FK
        text beneficiary_name
        text beneficiary_account_number
        numeric amount
        text note
        text status
        uuid reviewed_by FK
        timestamptz reviewed_at
        timestamptz created_at
    }

    outbox_events {
        bigserial id PK
        text event_type
        jsonb payload
        timestamptz created_at
        timestamptz published_at
    }
```

## Tables in `account_db`

### `users`

Stores registered customers and staff reviewers for authentication and authorization.

| Column | Type | Nullable | Default | Constraints |
| :--- | :--- | :--- | :--- | :--- |
| `id` | `UUID` | No | `gen_random_uuid()` | Primary key |
| `email` | `TEXT` | No | | `UNIQUE` |
| `full_name` | `TEXT` | No | | |
| `password_hash` | `TEXT` | No | | |
| `role` | `TEXT` | No | | `CHECK (role IN ('customer', 'staff'))` |
| `created_at` | `TIMESTAMPTZ` | No | `NOW()` | |

### `accounts`

Holds customer payment accounts and available balances in a single currency.

| Column | Type | Nullable | Default | Constraints |
| :--- | :--- | :--- | :--- | :--- |
| `id` | `UUID` | No | `gen_random_uuid()` | Primary key |
| `user_id` | `UUID` | No | | `UNIQUE`, `REFERENCES users(id)` |
| `account_number` | `TEXT` | No | | `UNIQUE` |
| `balance` | `NUMERIC(14,2)` | No | `0.00` | `CHECK (balance >= 0)` |
| `currency` | `VARCHAR(3)` | No | `'NPR'` | |
| `updated_at` | `TIMESTAMPTZ` | No | `NOW()` | |

### `beneficiaries`

Stores saved transfer recipients owned by a user.

| Column | Type | Nullable | Default | Constraints |
| :--- | :--- | :--- | :--- | :--- |
| `id` | `UUID` | No | `gen_random_uuid()` | Primary key |
| `user_id` | `UUID` | No | | `REFERENCES users(id)` |
| `name` | `TEXT` | No | | |
| `account_number` | `TEXT` | No | | |
| `bank_name` | `TEXT` | No | | |
| `created_at` | `TIMESTAMPTZ` | No | `NOW()` | |

- Table constraint: `UNIQUE (user_id, account_number)` prevents a user from saving the same recipient account number twice.

### `transactions`

Ledger of outgoing transfers. Amount and parties never change after insert; only status and review fields are updated by staff.

| Column | Type | Nullable | Default | Constraints |
| :--- | :--- | :--- | :--- | :--- |
| `id` | `UUID` | No | `gen_random_uuid()` | Primary key |
| `reference` | `TEXT` | No | | `UNIQUE` |
| `from_account_id` | `UUID` | No | | `REFERENCES accounts(id)` |
| `beneficiary_id` | `UUID` | Yes | | `REFERENCES beneficiaries(id) ON DELETE SET NULL` |
| `beneficiary_name` | `TEXT` | No | | Snapshot at transfer time |
| `beneficiary_account_number` | `TEXT` | No | | Snapshot at transfer time |
| `amount` | `NUMERIC(14,2)` | No | | `CHECK (amount > 0)` |
| `note` | `TEXT` | Yes | | |
| `status` | `TEXT` | No | | `CHECK (status IN ('completed', 'flagged', 'approved'))` |
| `reviewed_by` | `UUID` | Yes | | `REFERENCES users(id)` |
| `reviewed_at` | `TIMESTAMPTZ` | Yes | | |
| `created_at` | `TIMESTAMPTZ` | No | `NOW()` | |

### `outbox_events`

Transactional outbox recording domain events inside the same database transaction as account and transaction writes.

| Column | Type | Nullable | Default | Constraints |
| :--- | :--- | :--- | :--- | :--- |
| `id` | `BIGSERIAL` | No | sequence | Primary key |
| `event_type` | `TEXT` | No | | |
| `payload` | `JSONB` | No | | |
| `created_at` | `TIMESTAMPTZ` | No | `NOW()` | |
| `published_at` | `TIMESTAMPTZ` | Yes | | `NULL` while pending relay |

## Indexes and Query Rationale

| Index | Table | Definition | Reason |
| :--- | :--- | :--- | :--- |
| `idx_transactions_from_account_created_at` | `transactions` | `(from_account_id, created_at DESC)` | Supports fast paginated lookup of a customer's transfer history ordered newest-first without sorting the full table. |
| `idx_transactions_status_created_at` | `transactions` | `(status, created_at DESC)` | Supports staff review queue queries filtering by `status` (such as `flagged`) ordered newest-first. |
| `idx_outbox_events_unpublished` | `outbox_events` | `(id) WHERE published_at IS NULL` | Partial index keeps only unpublished rows indexed so the outbox relay poller scans minimal data. |

## How the Outbox Table Works

1. During a completed transfer, `account-service` updates `accounts` / `transactions` and inserts a row into `outbox_events` within the same PostgreSQL transaction.
2. If the database transaction rolls back, no event is emitted; if it commits, the event is durable even if Kafka is temporarily unreachable.
3. The background relay queries `outbox_events` using `idx_outbox_events_unpublished` (`WHERE published_at IS NULL`), publishes each event to Kafka, and sets `published_at` only after a successful synchronous produce. A crash before transaction commit may publish duplicates.

## Tables in `notification_db`

The service embeds its own migration under `services/notification-service/migrations/`. Notification storage has no foreign keys into `account_db`, which keeps the service database independently deployable.

### `audit_logs`

Stores an immutable audit record for each supported event. `source_event_id` uses the format `account-service:{outbox id}` and is unique so redelivery is safe.

| Column | Type | Nullable | Default | Constraints |
| :--- | :--- | :--- | :--- | :--- |
| `id` | `BIGSERIAL` | No | sequence | Primary key |
| `source_event_id` | `TEXT` | No | | `UNIQUE` |
| `event_type` | `TEXT` | No | | |
| `actor_user_id` | `UUID` | No | | |
| `entity_type` | `TEXT` | No | | |
| `entity_id` | `UUID` | No | | |
| `payload` | `JSONB` | No | | Original event JSON |
| `occurred_at` | `TIMESTAMPTZ` | No | | Source event time |
| `recorded_at` | `TIMESTAMPTZ` | No | `NOW()` | Database record time |

### `notifications`

Stores user-visible transfer notification text. Amounts are preserved as strings when rendered.

| Column | Type | Nullable | Default | Constraints |
| :--- | :--- | :--- | :--- | :--- |
| `id` | `BIGSERIAL` | No | sequence | Primary key |
| `source_event_id` | `TEXT` | No | | `UNIQUE` |
| `user_id` | `UUID` | No | | |
| `type` | `TEXT` | No | | |
| `title` | `TEXT` | No | | |
| `body` | `TEXT` | No | | |
| `read_at` | `TIMESTAMPTZ` | Yes | | Null until read |
| `created_at` | `TIMESTAMPTZ` | No | `NOW()` | |

## Notification Indexes

| Index | Definition | Reason |
| :--- | :--- | :--- |
| `idx_notifications_user_created_at` | `(user_id, created_at DESC)` | Supports a user's notification feed ordered newest-first without sorting all notification rows. |

Each migration includes table and key-column comments plus a SQL reason comment directly above every explicit index.
