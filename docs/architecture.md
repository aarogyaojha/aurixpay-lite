# Architecture Overview

**TL;DR:** `account-service` commits completed transfers and their events together in `account_db`. A polling outbox relay publishes to single-node KRaft Kafka; notification and search consumers persist their results before committing offsets. Delivery is at least once, with database uniqueness and OpenSearch document IDs making redelivery idempotent.

## Components

| Component | Responsibility | Local endpoint |
| :--- | :--- | :--- |
| PostgreSQL | Separate `account_db` and `notification_db` databases | `127.0.0.1:5432` |
| Redis | Dashboard cache for `account-service` | `127.0.0.1:6379` |
| `account-service` | Auth, customer endpoints, transfers, outbox relay | `127.0.0.1:8080` |
| Kafka | Single-node KRaft broker and event topics | Internal `kafka:9092`, no host port |
| `notification-service` | Consumer group, audit and notification writes, health | `127.0.0.1:8081` |
| OpenSearch | Single-node transaction index, no replicas | `127.0.0.1:9200` |
| Vue frontend | Customer SPA, run locally with Vite | `localhost:5173` |

Compose runs Kafka 4.4.0 with a 768 MiB memory limit and a named data volume. Kafka's PLAINTEXT listener is private to the Compose network for local development. The initializer creates `transaction-events` with three partitions and `transaction-events.dlq` with one partition. Automatic topic creation is disabled. OpenSearch 3.10.1 is single-node, has a 1 GiB memory limit with a 512 MiB heap, disables the security plugin for local development, and binds its port to loopback only.

## Completed Transfer Event Flow

```mermaid
flowchart LR
    API["POST /api/v1/transfers"] --> TX["Postgres transaction"]
    TX --> ACCT[("account_db: accounts, transactions")]
    TX --> OUTBOX[("outbox_events")]
    OUTBOX --> RELAY["Polling outbox relay"]
    RELAY -->|synchronous, acks=all| TOPIC["Kafka: transaction-events"]
    TOPIC --> CONSUMER["notification-service group"]
    TOPIC --> INDEXER["search-indexer group"]
    CONSUMER -->|one DB transaction| AUDIT[("notification_db: audit_logs")]
    CONSUMER -->|same DB transaction| NOTIFS[("notification_db: notifications")]
    CONSUMER -->|after DB commit| OFFSET["Kafka offset commit"]
    CONSUMER -->|malformed or unsupported| DLQ["transaction-events.dlq"]
    INDEXER -->|bulk writes| SEARCH[("OpenSearch: transactions-v1")]
    ACCT -->|keyset batches of 500| REINDEX["/app/reindex"]
    REINDEX --> SEARCH
```

### Transfer and relay

`account-service` locks the beneficiary and sender account, debits the sender, inserts the completed transaction and inserts its version 1 `transfer.completed` event into `outbox_events` in one PostgreSQL transaction. A rollback therefore preserves both the prior balance and the absence of an event. Amounts remain decimal strings in the payload.

The relay polls every 500 ms by default. In one database transaction it selects unpublished rows in ascending id order using `FOR UPDATE SKIP LOCKED`, produces the batch synchronously with an idempotent franz-go producer and all acknowledgements, then sets `published_at` only after successful produce. The partial index on `(id) WHERE published_at IS NULL` supports this query. `SKIP LOCKED` lets concurrent relay workers claim other rows without waiting on rows already locked by another worker.

The Kafka message key is `fromAccountId`, preserving ordering for one account within its partition. Headers carry `event_id` and `event_type`. Delivery is at least once: a crash after Kafka accepts a batch but before the database transaction commits can cause that batch to be produced again. Consumers must therefore be idempotent. `account-service` health checks Postgres and Redis only, not Kafka, so transfers continue to commit outbox rows while the broker is unavailable.

### Notification consumer

`notification-service` consumes `transaction-events` as group `notification-service` with automatic offset commits disabled. A supported `transfer.completed` version 1 record creates `audit_logs` and `notifications` together, with unique `source_event_id` values in the form `account-service:{outbox id}`. Both inserts use `ON CONFLICT DO NOTHING`, so replay cannot duplicate either row. The amount is interpolated as a string, without floating-point conversion.

The consumer synchronously commits an offset only after the database transaction succeeds. A transient database or Kafka error leaves the offset uncommitted and processing retries with capped backoff. Unknown event types are logged at debug level and committed. Malformed JSON or an unsupported version is published to the DLQ with an error header, then committed so a poison record cannot block the partition. `notification-service` health checks Postgres and a Kafka ping within two seconds; it reports the failed dependency.

### Search indexing

The `search-indexer` group runs inside `account-service`, independently of its HTTP health check. It polls up to 100 records with a 500 ms fetch wait, then bulk-indexes version 1 `transfer.completed` events. Strict mappings admit only the transaction ID, user ID, sender account, reference, beneficiary snapshot, decimal-string amount, and creation time. Mutable status is excluded so a later staff status change does not require reindexing. The transaction ID is the OpenSearch `_id`, so retries overwrite the same document.

Offsets are committed only after every bulk item succeeds or a permanent 4xx item has been published to the DLQ. Request failures, 429 responses, and 5xx item errors retry without committing. Malformed payloads and unsupported versions are dead-lettered; unknown event types are committed for forward compatibility. Account health and transfers do not depend on Kafka or OpenSearch.

The Compose `seed` service runs the development seed and `/app/reindex` once per container start. It reports healthy when complete, then exits after a short health-check window so `docker compose up --wait` can verify initialization. Reindex reads `transactions` joined to `accounts` in ascending ID keyset batches of 500 and uses the same document ID and strict mapping. It can be run again safely to rebuild or catch up the index.

## Existing Customer Frontend

The Vue 3 frontend runs locally and uses Vite's `/api` proxy to reach `account-service`. Its auth store, role guards, customer views, and string plus `BigInt` money helpers remain independent of the event pipeline. The frontend is not part of Docker Compose.

## Planned

Transaction search endpoints, staff review endpoints and review events, notification read APIs, DLQ replay tooling, and a notification UI are not implemented.
