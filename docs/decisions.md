# Architecture and Design Decisions

**TL;DR:** This log records infrastructure, schema, security, concurrency, frontend, event-pipeline, and indexing decisions through Step 6a of AurixPay Lite. Each entry captures the context, chosen decision, and resulting trade-offs.

## 1. Single Postgres Container with Two Databases

- **Context:** `account-service` and `notification-service` need isolated schemas, while the local development laptop has 8 GB RAM.
- **Decision:** Run one `postgres:16-alpine` container with default database `account_db` and create `notification_db` via `docker/postgres/init/01-create-notification-db.sql`.
- **Consequence:** Saves memory and container overhead locally while keeping service schemas logically separated; production deployments could split them into separate instances later without schema changes.

## 2. Transactional Outbox (`outbox_events`)

- **Context:** Transfers must update balances and emit events to Kafka reliably without distributed two-phase commits.
- **Decision:** Store completed-transfer events in `outbox_events` inside `account_db` within the same PostgreSQL transaction as balance and `transactions` writes. A polling relay publishes unpublished rows synchronously and marks them published only after Kafka acknowledges the batch.
- **Consequence:** Preserves events while Kafka is down and gives at-least-once delivery. A crash between produce and database commit can republish a batch, so consumers must be idempotent.

## 3. Copy Beneficiary Name and Account Number onto `transactions`

- **Context:** Users can delete saved beneficiaries (`beneficiaries.id` uses `ON DELETE SET NULL` on `transactions.beneficiary_id`).
- **Decision:** Copy `beneficiary_name` and `beneficiary_account_number` directly onto each `transactions` row at creation time.
- **Consequence:** Historical statements and audit trails remain accurate even after a beneficiary is deleted, at the cost of small storage duplication.

## 4. `NUMERIC(14, 2)` for Money

- **Context:** Floating-point types (`FLOAT`, `DOUBLE PRECISION`) introduce binary rounding errors in financial calculations.
- **Decision:** Store `accounts.balance` and `transactions.amount` as `NUMERIC(14, 2)` with database-level `CHECK` constraints (`balance >= 0`, `amount > 0`).
- **Consequence:** Preserves exact base-10 arithmetic up to 12 integer digits and 2 decimal places while enforcing non-negative balances and positive transfer amounts in Postgres.

## 5. `TEXT` Instead of `VARCHAR` for Variable-Length Strings

- **Context:** PostgreSQL stores `TEXT` and `VARCHAR(n)` identically under the hood, except `VARCHAR(n)` adds a length check that requires schema migrations whenever limits grow.
- **Decision:** Use `TEXT` for variable-length string columns (`email`, `full_name`, `reference`, `note`, etc.), keeping `VARCHAR(3)` only for fixed 3-letter ISO currency codes (`currency`).
- **Consequence:** Simplifies schema evolution; any input length limits are enforced cleanly in Go request validation.

## 6. Ports Bound to `127.0.0.1` Only

- **Context:** Local containers run with development credentials and should not be exposed to LAN or public interfaces.
- **Decision:** Bind Postgres (`5432`) and Redis (`6379`) explicitly to `127.0.0.1` in `docker-compose.yml`.
- **Consequence:** Blocks external network access to local data stores while keeping `localhost` access working for local Go services and tools.

## 7. Container Memory Limits for an 8 GB Laptop

- **Context:** Running Postgres, Redis, Kafka, OpenSearch, Go services, and Vite on an 8 GB RAM host risks OOM kills if containers grow unbounded.
- **Decision:** Cap `postgres` at `256m`, `redis` at `96m`, Kafka at `768m` with a 512 MiB maximum heap, OpenSearch at `1g` with a fixed 512 MiB heap, and each Go service at `64m`.
- **Consequence:** Predictable memory footprint with bounded Redis cache eviction; heavy bulk queries or large datasets will require tuning or higher limits on larger machines.

## 8. Go Backend Services and Vue 3 Frontend

- **Context:** The hiring task targets a fast, strongly typed backend with low container memory usage and a reactive single-page web UI.
- **Decision:** Build backend microservices (`account-service`, `notification-service`) in Go and the web client (`frontend/`) in Vue 3.
- **Consequence:** Small compiled Go binaries keep runtime memory low alongside Kafka and OpenSearch, while Vue 3 provides a clean component and store model for customer and staff workflows.

## 9. HS256 JWT Signing with Explicit Algorithm Pinning

- **Context:** Access tokens need stateless verification in `account-service` without the operational overhead of RSA/ECDSA key rotation in early steps.
- **Decision:** Sign tokens with `HS256` using a required 32+ character `JWT_SECRET`, set `sub`, `role`, `iat`, `exp`, and `iss`, and reject any non-`HS256` token both via `jwt.WithValidMethods` and inside the key callback.
- **Consequence:** Blocks algorithm confusion attacks (`alg=none` or forcing asymmetric public-key verification under HMAC); requires rotating to asymmetric signing (RS256/EdDSA) if untrusted third-party services later need to verify tokens.

## 10. Bcrypt Cost 12 for Password Hashing

- **Context:** Stored passwords must resist offline brute-force cracking while remaining fast enough for interactive logins and unit tests on an 8 GB laptop.
- **Decision:** Use `golang.org/x/crypto/bcrypt` at cost `12` (`auth.BcryptCost = 12`).
- **Consequence:** Each hash/compare takes roughly 200ms on local CPU, strongly slowing password guessing without introducing login rate-queue bottlenecks for this prototype.

## 11. Embedded SQL Migrations Run on Server Startup

- **Context:** Manual `psql` migration commands are error-prone when rebuilding Compose volumes or starting fresh containers.
- **Decision:** Embed `services/account-service/migrations/*.sql` via `//go:embed *.sql` and execute pending migrations at `cmd/server` startup using `golang-migrate` with the `pgx/v5` database driver and `iofs` source driver.
- **Consequence:** The container image is self-contained and safe to restart repeatedly (`ErrNoChange` is a no-op); future multi-replica deployments should coordinate startup migrations or move them to a pre-deploy job.

## 12. Uniform Login Error and Dummy Bcrypt Timing Defense

- **Context:** Returning different messages or skipping password hashing for unknown emails allows attackers to enumerate valid accounts via error text or response latency.
- **Decision:** Return the same `401 INVALID_CREDENTIALS` payload for both wrong passwords and unknown emails, and run `auth.VerifyDummyPassword` against a runtime-generated bcrypt hash when an email is absent.
- **Consequence:** Prevents user enumeration via login responses at a fixed ~200ms CPU cost on unknown-email attempts.

## 13. HTTP 400 Bad Request for Validation Failures

- **Context:** REST APIs commonly choose either `400 Bad Request` or `422 Unprocessable Entity` for invalid payloads and field validation errors.
- **Decision:** Map malformed JSON and field-level validation failures uniformly to `400 Bad Request` with code `VALIDATION_FAILED` and `details: [{field, message}]`.
- **Consequence:** Keeps client error handling simple (one 400 contract for syntax and schema validation) while still surfacing per-field messages.

## 14. Pessimistic Row Lock (`SELECT ... FOR UPDATE`) vs Optimistic Locking

- **Context:** Concurrent transfers from the same customer account must never overdraft `accounts.balance`, even under heavy parallel bursts.
- **Decision:** Lock the beneficiary row (`FOR SHARE`) and then the sender's `accounts` row (`SELECT ... FOR UPDATE`) inside the transfer transaction before checking balance and debiting. Under PostgreSQL's default `READ COMMITTED` isolation level, `FOR UPDATE` causes waiting transactions to re-read the committed `balance` once the lock holder commits.
- **Consequence:** Concurrent transfers on one account serialize cleanly at the database with an up-to-date balance check, avoiding caller-side retry loops or optimistic version-conflict failures; cross-account contention is zero because each user locks only their own row.

## 15. Minor-Unit Integer Arithmetic (`int64` Paisa) for Money

- **Context:** Binary floating-point (`float64`) cannot represent base-10 decimals like `0.10` or `1250.50` accurately.
- **Decision:** Parse JSON string amounts strictly into `int64` minor units (paisa) in `internal/money`, perform all arithmetic in `int64`, and format back to fixed 2-decimal strings for `NUMERIC(14,2)` SQL parameters and API JSON responses.
- **Consequence:** Eliminates rounding drift while preserving exact compatibility with PostgreSQL `NUMERIC(14,2)` storage.

## 16. HTTP 404 for Foreign Resources (Beneficiaries)

- **Context:** Returning `403 Forbidden` when user A accesses or deletes user B's beneficiary ID confirms that the UUID exists in the database.
- **Decision:** Scope beneficiary lookups and deletes with `WHERE id = $1 AND user_id = $2` and return `404 NOT_FOUND` for both missing and foreign IDs.
- **Consequence:** Prevents IDOR enumeration/probing of other users' beneficiary UUIDs without altering legitimate caller behavior.

## 17. Post-Commit Redis Cache Invalidation

- **Context:** Deleting `dashboard:{userID}` before the database transaction commits creates a race window where a concurrent `GET /api/v1/dashboard` reads pre-commit data from Postgres and repopulates Redis with a stale balance.
- **Decision:** Issue `DEL dashboard:{userID}` strictly after `WithinTx` commits using a detached 2-second timeout (`context.WithoutCancel`), and log a warning without failing the transfer if Redis is unreachable.
- **Consequence:** Narrows stale pre-commit cache races without failing transfers on client disconnect; a concurrent reader that queried Postgres before the commit can still write stale data after `DEL`, bounded by the 60-second TTL.

## 18. Single-Sided Ledger Debit (External Beneficiaries Only)

- **Context:** AurixPay Lite models saved beneficiaries as external bank accounts (`name`, `account_number`, `bank_name`) rather than internal `accounts` rows.
- **Decision:** Debit only the sender's `accounts` row during `POST /api/v1/transfers`, without writing an offsetting internal credit leg.
- **Consequence:** Simplifies the prototype transfer transaction while preserving complete recipient snapshots on `transactions`; supporting internal wallet-to-wallet transfers later would require linking internal recipient accounts and locking both rows in deterministic ID order.

## 19. Native Fetch Wrapper over Axios

- **Context:** The Vue 3 client needs consistent Bearer header injection, backend `ApiError` parsing, 401 logout handling, and network failure mapping without bloating the bundle.
- **Decision:** Build a small typed wrapper around the browser's native `fetch` API (`frontend/src/api/http.ts`) instead of adding `axios`.
- **Consequence:** Zero extra runtime dependencies and easy `vi.stubGlobal('fetch', ...)` testing; request cancellation or retries remain explicit when needed.

## 20. `sessionStorage` Auth Token Persistence vs `httpOnly` Cookies

- **Context:** The JWT returned by `POST /api/v1/auth/login` must survive page reloads in the SPA without leaking across browser sessions or other tabs.
- **Decision:** Persist `{ token, user }` in `sessionStorage` inside the Pinia `auth` store, rather than `localStorage`.
- **Consequence:** Sessions clear automatically when the browser tab closes, but any JavaScript running on the origin (XSS) can still read `sessionStorage`; production deployments should move token transport to `httpOnly`, `Secure`, `SameSite` cookies.

## 21. Vite Same-Origin `/api` Proxy Without CORS

- **Context:** Running Vite on `:5173` and `account-service` on `:8080` across different origins during local development would otherwise require permissive CORS headers.
- **Decision:** Configure `vite.config.ts` `server.proxy` to forward `/api` to `http://127.0.0.1:8080`.
- **Consequence:** Keeps frontend API calls relative and same-origin without touching backend CORS middleware; production deployment will similarly serve static assets and `/api` behind one reverse proxy.

## 22. Money Kept as Strings and Compared via `BigInt` Minor Units

- **Context:** JavaScript `number` (`parseFloat`) uses IEEE-754 binary floating point and loses precision on decimal currencies.
- **Decision:** Keep all amounts as strings across API types and form state, validate and compare balances via `BigInt` minor units (`frontend/src/utils/money.ts`), and insert thousands separators by string manipulation.
- **Consequence:** Matches Go `int64` paisa rules with zero rounding drift while leaving final balance validation authoritative on the backend.

## 23. Search UI Deferred Until Query Endpoint Exists

- **Context:** `GET /api/v1/transactions` supports plain SQL `LIMIT/OFFSET` pagination without a `q` search query parameter. Transactions are indexed, but no query endpoint exists.
- **Decision:** Defer the search input on `/history` until an OpenSearch query endpoint is built.
- **Consequence:** Keeps the UI honest to existing backend capabilities and avoids dead or client-filtered search behavior over paginated slices.

## 24. Polling Outbox Relay Instead of CDC

- **Context:** Completed transfer events must reach Kafka without coupling a database commit to broker availability or adding a change-data-capture platform.
- **Decision:** Poll `outbox_events` in small batches using row locks, `SKIP LOCKED`, and a partial unpublished-row index.
- **Consequence:** The service remains available during broker outages and has bounded default relay latency of 500 ms. Polling adds database reads and does not provide sub-millisecond delivery.

## 25. At-Least-Once Delivery with an Idempotent Consumer

- **Context:** A process can crash after Kafka accepts records but before the outbox transaction commits.
- **Decision:** Set `published_at` only after a synchronous produce succeeds, then commit the database transaction. Uniqueness constraints and `ON CONFLICT DO NOTHING` make consumer writes idempotent.
- **Consequence:** Events are not lost on producer failures, but a crash in the produce-to-commit window can yield duplicates.

## 26. Kafka Message Key by Sender Account

- **Context:** Events from one account should remain ordered while using more than one topic partition.
- **Decision:** Use payload `fromAccountId` as the Kafka message key.
- **Consequence:** All events for an account are routed to one partition, while different accounts can be processed in parallel.

## 27. Three Partitions for `transaction-events`

- **Context:** The event topic should permit parallel consumer work while remaining small for local development.
- **Decision:** Create `transaction-events` with three partitions and replication factor one.
- **Consequence:** Supports up to three active consumer assignments for this topic; a single broker provides no replica failover.

## 28. Poison Events Go to a Dead-Letter Topic

- **Context:** Malformed JSON and unsupported payload versions must not block a partition.
- **Decision:** Publish the original record to `transaction-events.dlq` with an `error` header, then commit the source offset.
- **Consequence:** Later records can proceed, but DLQ replay is a manual operation because no replay tooling exists.

## 29. Commit Consumer Offset After Database Commit

- **Context:** Committing Kafka first could lose an event if the database transaction fails.
- **Decision:** Disable automatic offset commits and synchronously commit an offset only after the audit and notification transaction succeeds, or after a poison record is durably sent to the DLQ.
- **Consequence:** A crash after database commit but before offset commit causes redelivery; unique source event identifiers prevent duplicate rows.

## 30. franz-go and CGO-Free Go Builds

- **Context:** Both services need a Kafka client without native build dependencies or a larger runtime image.
- **Decision:** Use `github.com/twmb/franz-go/pkg/kgo` in both modules and build with `CGO_ENABLED=0`.
- **Consequence:** Kafka support works in static Go builds without requiring CGO toolchains.

## 31. Service-Specific Health Dependencies

- **Context:** Kafka must not prevent transfers from being accepted and stored in the account outbox, while the consumer requires Kafka to function.
- **Decision:** `account-service` health checks Postgres and Redis only. `notification-service` health checks Postgres and Kafka within a two-second timeout.
- **Consequence:** The producer remains healthy during Kafka outages and the consumer reports its unavailable broker.

## 32. Shared Topic for Future Event Types

- **Context:** Additional domain events and consumer groups may be added without proliferating narrowly scoped topics.
- **Decision:** Use `transaction-events` for current and future transaction-related event types, with each consumer group independently subscribing.
- **Consequence:** Consumers must ignore and commit unknown event types for forward compatibility.

## 33. Bound Outbox Publish Time

- **Context:** A synchronous Kafka publish happens while the relay transaction holds locks on unpublished outbox rows. A franz-go publish can remain blocked after its context deadline, keeping those locks open.
- **Decision:** Enforce `OUTBOX_PUBLISH_TIMEOUT` (default `10s`) with a relay-owned timer outside the publisher call. Pass the parent context to the publisher goroutine, and allow at most one publish to remain active.
- **Consequence:** On timeout the relay returns an error and rolls back the transaction regardless of Kafka client cancellation behavior. Further cycles back off without starting another publish until the abandoned call finishes. The batch is then selected and published again, so a late successful produce may be duplicated and consumers must be idempotent.

## 34. Dead-Letter Permanent Consumer Database Errors

- **Context:** Retrying a permanently invalid database write forever would hold up the consumer partition and prevent later valid records from being processed.
- **Decision:** Treat PostgreSQL SQLSTATE classes 22 and 23 as permanent, publish the record to `transaction-events.dlq` with an error header, and commit its source offset only after the DLQ publish succeeds. Other database errors remain transient and are retried.
- **Consequence:** Constraint and data errors do not block later events, while connection, timeout, and serialization errors retain the retry behavior.

## 35. Strict Index of Immutable Transaction Fields

- **Context:** The transaction index needs a stable record for each completed transfer, without requiring reindexing whenever mutable application state changes.
- **Decision:** Create `transactions-v1` with strict mappings for immutable transaction identity, account, reference, beneficiary snapshot, decimal-string amount, and creation time. Use the transaction ID as the OpenSearch `_id`; do not index status.
- **Consequence:** Duplicate delivery overwrites one document, unexpected fields fail rather than silently changing the schema, and later staff status changes do not require a reindex.

## 36. Search Indexer in `account-service`

- **Context:** Completed transfer events already flow through Kafka, and OpenSearch availability must not affect transfer acceptance or the account health check.
- **Decision:** Run the `search-indexer` consumer group inside `account-service`, with auto-commit disabled and polls capped at 100 records with a 500 ms fetch wait. Commit only after all bulk items succeed or permanent item failures reach the DLQ.
- **Consequence:** A new group starts from the earliest retained event so it catches up if the indexer joined late. Request failures, 429 responses, and 5xx item errors retry without committing; permanent 4xx item errors and malformed events are dead-lettered so a poison record does not block the partition. Consumer redelivery may overwrite the same document ID.

## 37. Plain `net/http` OpenSearch Client

- **Context:** The indexing pipeline needs a small OpenSearch HTTP client without adding a Go module dependency.
- **Decision:** Use the standard-library `net/http` client with an explicit request timeout for index creation and bulk requests.
- **Consequence:** Keeps the account-service dependency set unchanged; client behavior and bulk response parsing are covered with local tests.

## 38. Local OpenSearch Security Trade-Off

- **Context:** The development Compose stack uses private container networking and does not contain production credentials or network exposure.
- **Decision:** Disable the OpenSearch security plugin for local development and bind port 9200 to `127.0.0.1`.
- **Consequence:** Local curl inspection is simple, but the node is not configured for production and is not exposed to the LAN.

## 39. Seed and Reindex Startup Job

- **Context:** A fresh local stack should contain the demo dataset in both Postgres and OpenSearch without manual startup steps.
- **Decision:** The Compose `seed` service waits for `account-service` and OpenSearch health, runs `/app/seed`, then `/app/reindex` once per container start. It reports healthy when complete and exits after a short health-check window so `docker compose up --wait` can include the initialized data.
- **Consequence:** `docker compose up` provides a demo-ready index, and rerunning the reindex command is safe. Mapping changes still require a new index version and a reindex.
