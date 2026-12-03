# Architecture and Design Decisions

**TL;DR:** This log records key infrastructure, schema, security, and stack decisions made in Step 1 of AurixPay Lite. Each entry captures the context, chosen decision, and resulting trade-offs.

## 1. Single Postgres Container with Two Databases

- **Context:** `account-service` and `notification-service` need isolated schemas, while the local development laptop has 8 GB RAM.
- **Decision:** Run one `postgres:16-alpine` container with default database `account_db` and create `notification_db` via `docker/postgres/init/01-create-notification-db.sql`.
- **Consequence:** Saves memory and container overhead locally while keeping service schemas logically separated; production deployments could split them into separate instances later without schema changes.

## 2. Transactional Outbox (`outbox_events`)

- **Context:** Transfers must update balances and emit events to Kafka reliably without distributed two-phase commits.
- **Decision:** Store domain events in `outbox_events` inside `account_db` within the same PostgreSQL transaction as balance and `transactions` writes, and relay unpublished rows asynchronously.
- **Consequence:** Guarantees at-least-once event publication and prevents lost notifications if Kafka is briefly unavailable; downstream consumers must handle idempotent event processing.

## 3. Copy Beneficiary Name and Account Number onto `transactions`

- **Context:** Users can edit or delete saved beneficiaries (`beneficiaries.id` uses `ON DELETE SET NULL` on `transactions.beneficiary_id`).
- **Decision:** Copy `beneficiary_name` and `beneficiary_account_number` directly onto each `transactions` row at creation time.
- **Consequence:** Historical statements and audit trails remain accurate even after a beneficiary is deleted or modified, at the cost of small storage duplication.

## 4. `NUMERIC(14, 2)` for Money

- **Context:** Floating-point types (`FLOAT`, `DOUBLE PRECISION`) introduce binary rounding errors in financial calculations.
- **Decision:** Store `accounts.balance` and `transactions.amount` as `NUMERIC(14, 2)` with database-level `CHECK` constraints (`balance >= 0`, `amount > 0`).
- **Consequence:** Preserves exact base-10 arithmetic up to 12 integer digits and 2 decimal places while enforcing non-negative balances and positive transfer amounts in Postgres.

## 5. `TEXT` Instead of `VARCHAR` for Variable-Length Strings

- **Context:** PostgreSQL stores `TEXT` and `VARCHAR(n)` identically under the hood, except `VARCHAR(n)` adds a length check that requires schema migrations whenever limits grow.
- **Decision:** Use `TEXT` for variable-length string columns (`email`, `full_name`, `reference`, `note`, etc.), keeping `VARCHAR(3)` only for fixed 3-letter ISO currency codes (`currency`).
- **Consequence:** Simplifies schema evolution; any input length limits will be enforced cleanly in Go request validation (Planned).

## 6. Ports Bound to `127.0.0.1` Only

- **Context:** Local containers run with development credentials and should not be exposed to LAN or public interfaces.
- **Decision:** Bind Postgres (`5432`) and Redis (`6379`) explicitly to `127.0.0.1` in `docker-compose.yml`.
- **Consequence:** Blocks external network access to local data stores while keeping `localhost` access working for local Go services and tools.

## 7. Container Memory Limits for an 8 GB Laptop

- **Context:** Running Postgres, Redis, and later Kafka, OpenSearch, Go services, and Vite on an 8 GB RAM host risks OOM kills if containers grow unbounded.
- **Decision:** Cap `postgres` at `256m` (`mem_limit: 256m`) and `redis` at `96m` (`mem_limit: 96m` plus `--maxmemory 64mb --maxmemory-policy allkeys-lru`).
- **Consequence:** Predictable memory footprint with bounded Redis cache eviction; heavy bulk queries or large datasets will require tuning or higher limits on larger machines.

## 8. Go Backend Services and Vue 3 Frontend

- **Context:** The hiring task targets a fast, strongly typed backend with low container memory usage and a reactive single-page web UI.
- **Decision:** Build backend microservices (`account-service`, `notification-service`) in Go and the web client (`frontend/`) in Vue 3.
- **Consequence:** Small compiled Go binaries keep runtime memory low alongside Kafka and OpenSearch, while Vue 3 provides a clean component and store model for customer and staff workflows.
