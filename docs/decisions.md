# Architecture and Design Decisions

**TL;DR:** This log records key infrastructure, schema, security, concurrency, frontend, and stack decisions made across Steps 1 to 4 of AurixPay Lite. Each entry captures the context, chosen decision, and resulting trade-offs.

## 1. Single Postgres Container with Two Databases

- **Context:** `account-service` and `notification-service` need isolated schemas, while the local development laptop has 8 GB RAM.
- **Decision:** Run one `postgres:16-alpine` container with default database `account_db` and create `notification_db` via `docker/postgres/init/01-create-notification-db.sql`.
- **Consequence:** Saves memory and container overhead locally while keeping service schemas logically separated; production deployments could split them into separate instances later without schema changes.

## 2. Transactional Outbox (`outbox_events`)

- **Context:** Transfers must update balances and emit events to Kafka reliably without distributed two-phase commits.
- **Decision:** Store domain events in `outbox_events` inside `account_db` within the same PostgreSQL transaction as balance and `transactions` writes, and relay unpublished rows asynchronously (`Planned`; rows are written today, nothing publishes them to Kafka yet).
- **Consequence:** Guarantees at-least-once event publication once the relay is built and prevents lost notifications if Kafka is briefly unavailable; downstream consumers must handle idempotent event processing.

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

- **Context:** Running Postgres, Redis, and later Kafka, OpenSearch, Go services, and Vite on an 8 GB RAM host risks OOM kills if containers grow unbounded.
- **Decision:** Cap `postgres` at `256m` (`mem_limit: 256m`) and `redis` at `96m` (`mem_limit: 96m` plus `--maxmemory 64mb --maxmemory-policy allkeys-lru`).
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

## 23. Search UI Deferred Until OpenSearch Backend Exists

- **Context:** `GET /api/v1/transactions` currently supports plain SQL `LIMIT/OFFSET` pagination without a `q` search query parameter.
- **Decision:** Defer the search input on `/history` until the OpenSearch indexing and query backend step is built.
- **Consequence:** Keeps the UI honest to existing backend capabilities and avoids dead or client-filtered search behavior over paginated slices.
