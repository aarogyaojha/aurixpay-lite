# Notes: Assumptions, Known Limitations, Improvements

**TL;DR:** All required customer and staff features are implemented and run with one `docker compose up`. This file lists what I assumed, what is deliberately simple or missing, and what I would improve with more time. Nothing here is hidden elsewhere: each item is true of the current repository.

## Submission status against the brief

- **Done:** token login, dashboard, beneficiaries, transfers with validation, paginated history with search, staff list with filters, flag and approve; Vue 3 frontend; two Go services; PostgreSQL with migrations, seed data and documented indexes; Redis cache with invalidation; Kafka events; OpenSearch search; versioned REST API with an OpenAPI file; local HTTPS; role-based access; unit tests; one-command Compose stack.
- **Bonus:** structured JSON logs and a health endpoint per service are done. Login rate limiting is not done.
- **Not delivered:** the optional screen recording. I would walk through the running application in the interview instead.

## Assumptions

- **Single currency (NPR).** There is no currency conversion.
- **Beneficiaries are external bank accounts.** A transfer debits the sender and has no credit leg. Customers cannot send to each other inside the system.
- **No real banking rails.** Transfers settle immediately inside `account_db`.
- **Demo data.** Seeded users are `alice`, `bob`, `carol` (customers) and `staff` (all `@aurix.test`). Alice's 8 historical transactions are demo data and do not reconcile with her 50000.00 opening balance. Some are seeded as `flagged` or `approved` so the staff screen has variety.
- **Flagging is a review marker only.** It does not hold, block or reverse funds, because the money has already left. Staff can switch a transaction between `flagged` and `approved`, but cannot set it back to `completed`.
- **Local environment.** Everything is sized for an 8 GB laptop. The whole stack measured about 1 GiB at rest, with OpenSearch the largest (about 750 to 890 MiB of its 1 GiB limit).
- **Docker Desktop on Linux** only bind-mounts folders under your home directory, so clone the repository under `~` and not `/tmp`.

## Known limitations

**Product behaviour**
- **No idempotency key on transfers.** The submit button is disabled while a request is pending, but a lost response followed by a manual retry can send money twice.
- **Search backends differ slightly.** OpenSearch matches the beneficiary name by word prefix ("Rame" finds "Ramesh Adhikari"). The PostgreSQL fallback matches any substring, so "hikari" would match only in the fallback.
- **Search window.** OpenSearch search is limited to 10,000 results (`from + size`) and returns 400 beyond that. Staff filtering uses PostgreSQL filters only, with no free-text search.
- **Index lag.** A new transfer is searchable about one second later. After an OpenSearch outage, catch-up can take up to about a minute because of the indexer backoff. The fallback triggers only on an OpenSearch error or timeout, not when the index is merely behind.
- **Staff actions are not evented.** They are stored in `reviewed_by` and `reviewed_at` only, are not audited by `notification-service`, and have no reason or comment field. Status is not indexed, so search results are unaffected.
- **No notification API or UI.** `notification-service` stores notifications, but nothing reads them yet.

**Security**
- **JWT in `sessionStorage`.** Readable by JavaScript (XSS risk), unlike an `httpOnly` cookie. There are no refresh tokens or revocation, and the role comes from the token, so a role change applies only after it expires (60 minutes by default).
- **Client-side role is a UI hint only.** The server checks the role on every protected endpoint.
- **HS256 with a shared secret.** Another service that verifies tokens would need the same secret. RS256 or EdDSA with JWKS would avoid that.
- **No login rate limiting.** Brute-force protection is not implemented.
- **Local TLS is self-signed.** Caddy's internal CA issues the certificate, so browsers warn. There is no HTTP to HTTPS redirect and no HSTS locally. Ports 8080, 8081 and 9200 stay published on loopback for debugging.
- **CSP allows inline styles** for the current UI.
- **Local infrastructure trade-offs.** Kafka uses PLAINTEXT without authentication, the OpenSearch security plugin is disabled, `DATABASE_URL` uses `sslmode=disable` inside the private network, the Redis password appears in container arguments, both services share one PostgreSQL user, and `env_file` passes the whole `.env` to the Go services. Do not reuse this configuration in production.

**Reliability and operations**
- **At-least-once delivery.** A crash between produce and commit, or a publish that finishes after its transaction was rolled back, can duplicate a batch. Consumers are idempotent.
- **Relay ordering.** Per-account ordering holds with one relay instance. With several, `SKIP LOCKED` lets batches interleave.
- **Outbox poison row.** One permanently malformed outbox payload would block later rows. The current producer cannot emit one, and there is no quarantine.
- **Retries have no maximum count** for transient errors in the consumers. Permanent database errors (SQLSTATE classes 22 and 23) go to the DLQ.
- **No DLQ replay tooling.** Replay is manual.
- **Dashboard cache staleness.** Cache-aside with delete after commit narrows but does not remove the race where a reader re-caches data loaded just before a commit. The 60 s TTL bounds it.
- **Single-node infrastructure.** One Kafka broker and one OpenSearch node with no replicas. Mapping changes need a new index version and a reindex (no alias swap).
- **Init scripts run once.** `docker/postgres/init` only runs when the Postgres volume is created. Use `docker compose down -v` to re-run it.
- **Manual `.env`.** Copy `.env.example` to `.env` first. The Compose file forbids hardcoded credential fallbacks on purpose.

**Testing and delivery**
- **Tests.** Go unit tests use fakes for the transfer logic, handlers, outbox relay, consumers, indexer, search and staff review. Frontend tests use Vitest. Integration tests (build tag `integration`, including the 20-way concurrent transfer test) need the Compose PostgreSQL.
- **No CI pipeline and no end-to-end browser tests.** The UI was checked by hand.

## What I would improve with more time

1. Add `Idempotency-Key` handling on transfers (a unique key stored with the transaction, checked inside the locked transaction).
2. Rate-limit login in Redis and move the session to an `httpOnly` cookie with refresh-token rotation.
3. Publish staff review events so they are audited and notify the customer, and add a notification API and UI.
4. Add a GitHub Actions pipeline (vet, unit tests, integration tests against a service container, frontend build) and Playwright end-to-end tests.
5. Add DLQ replay tooling, an outbox quarantine for permanently failing rows, and retry limits in the consumers.
6. Make both search backends use the same matching rules, and use an index alias for zero-downtime mapping changes.
7. Production hardening: Kafka and OpenSearch authentication and TLS, a trusted certificate, secrets from a vault, replicas, metrics and tracing.