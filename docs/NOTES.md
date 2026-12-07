# Notes, Assumptions, and Limitations

**TL;DR:** Captures verified assumptions, current limitations, and future improvements as of Step 6a. Only facts true of the implemented repository state are listed.

## Assumptions

- **Single currency (`NPR`):** `accounts.currency` defaults to `'NPR'`, and `transactions` has no currency conversion or multi-currency columns.
- **External-only beneficiaries:** Saved beneficiaries represent external bank accounts (`account_number`, `bank_name`), so transfers debit the sender account without an internal credit leg.
- **Dummy local users and demo seed history:** The system is seeded with local `customer` and `staff` records (`alice@aurix.test`, `bob@aurix.test`, `carol@aurix.test`, `staff@aurix.test`). Alice's 8 seeded historical transactions are demo data for dashboard and pagination display and do not reconcile with her `50000.00 NPR` opening balance.
- **No real bank integration:** Transfers settle immediately inside `account_db` with no external banking rails, clearing networks, or payment gateways.
- **Local Docker Compose environment:** Services run on an 8 GB RAM development laptop with ports bound to `127.0.0.1`.
- **Local Kafka security:** Kafka uses PLAINTEXT inside the private Compose network with no authentication. This is a local-development trade-off, not a production security configuration.
- **Single broker:** Kafka runs as one KRaft broker with replication factor one, so broker or host failure has no replica failover.
- **Outbox latency:** The relay polls every 500 ms by default. Published transfer events are normally delivered within a poll cycle plus Kafka and consumer processing time.
- **Outbox publish deadline:** The relay enforces a 10-second default deadline outside the Kafka client, so an unresponsive publish cannot keep its database transaction open. It does not start another publish while a timed-out one remains active. After that publish finishes, the rolled-back batch is retried and may be duplicated; consumers must be idempotent.
- **Relay ordering scope:** Per-account publish ordering holds with one relay instance. `SKIP LOCKED` lets multiple instances claim different batches, which can interleave that ordering.
- **Outbox poison row:** A permanently malformed outbox payload would keep the oldest batch failing and block later rows. Current account-service producer code emits valid event payloads, and no outbox quarantine exists.
- **Consumer retries:** Transient notification database and Kafka failures retry indefinitely with backoff. There is no maximum retry count; permanent SQLSTATE class 22 and 23 errors are sent to the DLQ.
- **Shared development database user:** Both services use the same PostgreSQL user in local Compose, but connect to separate `account_db` and `notification_db` databases.
- **Local OpenSearch security:** The OpenSearch security plugin is disabled for local development, and port 9200 is bound to `127.0.0.1` only. Do not reuse this configuration for production.
- **OpenSearch node sizing:** OpenSearch 3.10.1 runs as a single node with a 512 MiB Java heap and a 1 GiB container limit. The strict transaction index has one shard and zero replicas.
- **OpenSearch memory headroom:** A fresh-stack startup measured 887.7 MiB of container use against the 1 GiB limit; earlier starts were OOM-killed under higher host memory pressure. Avoid concurrent memory-heavy builds on this 8 GB development host.
- **OpenSearch memory mapping:** `node.store.allow_mmap=false` is not set. No `vm.max_map_count` bootstrap failure was observed.
- **Search-index lag:** A transfer is normally indexed about one second after creation, depending on relay polling, the 500 ms indexer batch window, and service load.
- **Search-indexer retry:** Transient Kafka or OpenSearch failures leave offsets uncommitted and retry with capped backoff. There is no maximum retry count.

## Known Limitations

- **No idempotency key on transfers:** `POST /api/v1/transfers` does not accept an `Idempotency-Key` header yet; double submission is prevented client-side only (by disabling the submit button and guarding `submitting` state), so network retries could still execute a second transfer.
- **Token stored in `sessionStorage`:** The JWT is persisted in `sessionStorage` (tab-scoped, cleared on tab close), which remains accessible to JavaScript (XSS risk) unlike `httpOnly` cookies.
- **Client role is only a UI hint:** The role stored beside the token in `sessionStorage` drives frontend routing only. `account-service` independently enforces authorization from the validated JWT on every protected endpoint.
- **No refresh tokens:** `account-service` issues short-lived (`JWT_TTL`, default `60m`) access tokens only; session renewal and token revocation are not implemented.
- **No HTTPS yet:** `account-service` serves plain HTTP on `127.0.0.1:8080` and Vite serves HTTP on `localhost:5173`; TLS termination is Planned.
- **Frontend not containerized yet:** `frontend/` runs locally via `npm run dev` and is not added to `docker-compose.yml` yet.
- **No search endpoint or UI yet:** Transactions are indexed in OpenSearch, but `/history` still provides paginated SQL history (`page`, `pageSize`) only; search queries and the UI are not implemented.
- **Index mapping evolution:** A mapping change requires a new index version and a reindex. There is no alias swap workflow yet.
- **Single-node OpenSearch:** The local OpenSearch node has no replicas or failover.
- **No login rate limiting yet:** Redis caches `dashboard:{userID}` and answers `/healthz`, but brute-force rate limiting on `POST /api/v1/auth/login` is not implemented yet.
- **HS256 shared secret limits:** Tokens are signed symmetrically with `JWT_SECRET`; any future service verifying JWTs locally would have to share the signing secret rather than validating against a public key.
- **JWT role propagation delay:** `Authenticate` and `RequireRole` read the user's `role` directly from the JWT claims rather than querying Postgres on every request, so a role change applies only after the token expires (default 60 minutes).
- **Cache-aside staleness bounded by TTL:** A concurrent `GET /api/v1/dashboard` that reads Postgres just before a transfer commits can still write pre-commit data to Redis after the post-commit `DEL`; staleness is bounded by the 60-second TTL.
- **Local Compose security trade-offs:** `redis` passes `--requirepass` in container command arguments (local development only), `DATABASE_URL` uses `sslmode=disable` inside the private Compose network, and `env_file: .env` passes all `.env` variables to `account-service`.
- **No DLQ replay tooling:** Poison events are sent to `transaction-events.dlq` and committed on the source topic; replay is manual.
- **No notification API or UI yet:** `notification-service` persists notifications, but does not expose a read or mark-as-read endpoint, and the frontend does not show them.
- **Staff review and search are Planned:** Rule-based flagging, staff approval endpoints, and OpenSearch search (`q` parameter) are not built yet.
- **Postgres init scripts run once per volume:** `docker/postgres/init/01-create-notification-db.sql` runs only when the `postgres_data` volume is created empty.
- **Manual `.env` setup:** `docker compose up -d` fails unless `.env` exists in the repository root (copied from `.env.example`), because `docker-compose.yml` intentionally forbids hardcoded credential fallbacks.

## Future Improvements

- Add `Idempotency-Key` handling (stored in Redis or Postgres) for `POST /api/v1/transfers` to make client retries safe.
- Add Redis-backed rate limiting on `POST /api/v1/auth/login` and token revocation or refresh-token rotation if sessions grow longer.
- Switch from HS256 to RS256/EdDSA with JWKS if multiple microservices need independent stateless token verification.
- Add DLQ replay tooling, notification read APIs and UI, OpenSearch transaction search, and the staff review workflow.

## Transaction Search (Step 6b)

- Index lag: Newly committed transfers become searchable in OpenSearch after about 1 second (outbox poll interval plus Kafka consumer and OpenSearch refresh).
- Catch-up lag: After an OpenSearch outage, the Kafka indexer consumer catches up from its last committed offset, so recently created transfers may temporarily miss in OpenSearch until catch-up completes.
- Result window: Customer search enforces a 10,000 result pagination window (`from + size <= 10000`) and returns `400 VALIDATION_FAILED` beyond that limit.
- Fallback behavior: PostgreSQL search fallback triggers only when OpenSearch returns an error or exceeds `SEARCH_TIMEOUT` (default 2s), never for empty result sets.

## Staff Review (Step 7)

- Staff actions are recorded in `reviewed_by` and `reviewed_at` on `transactions` only; they are not published as Kafka events and are not audited by `notification-service`.
- A staff status change (`flagged` or `approved`) is not re-indexed in OpenSearch because transaction status is not indexed and customer search hydrates status from PostgreSQL.
- There is no flagged-reason note field on staff status updates.

## HTTPS Edge (Step 8)

- Local TLS uses Caddy's internal CA and a runtime-generated self-signed certificate. Browsers warn because the local CA is not trusted by default; removing the `caddy_data` volume regenerates the certificate.
- The frontend Content-Security-Policy allows inline styles for the current UI.
- Ports 8080, 8081, and 9200 remain published on loopback for development and debugging.
- Local Caddy has no HTTP-to-HTTPS redirect and does not send HSTS.
