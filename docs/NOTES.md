# Notes, Assumptions, and Limitations

**TL;DR:** Captures verified baseline assumptions, current limitations, and future improvements as of Step 2. Only facts true of the current repository state are listed.

## Assumptions

- **Single currency (`NPR`):** `accounts.currency` defaults to `'NPR'`, and `transactions` has no currency conversion or multi-currency columns.
- **Dummy local users only:** The system is a hiring-task prototype seeded with local `customer` and `staff` records (`alice@aurix.test`, `bob@aurix.test`, `carol@aurix.test`, `staff@aurix.test`); there is no integration with external identity providers.
- **No real bank integration:** Beneficiaries and transfers are simulated inside `account_db` with no external banking rails, clearing networks, or payment gateways.
- **Local Docker Compose environment:** Services are configured to run on a single 8 GB RAM development laptop with ports bound to `127.0.0.1`.

## Known Limitations

- **No refresh tokens:** `account-service` issues short-lived (`JWT_TTL`, default `60m`) access tokens only; session renewal and token revocation are not implemented.
- **No HTTPS yet:** `account-service` serves plain HTTP on `127.0.0.1:8080`; TLS termination via reverse proxy or container certs is Planned.
- **No login rate limiting yet:** Redis is connected and checked by `/healthz`, but brute-force rate limiting on `POST /api/v1/auth/login` is not implemented yet.
- **HS256 shared secret limits:** Tokens are signed symmetrically with `JWT_SECRET`; any future service verifying JWTs locally would have to share the signing secret rather than validating against a public key.
- **Business endpoints still Planned:** Accounts, beneficiaries, transfers, staff review, `notification-service`, Kafka, OpenSearch, and the Vue 3 frontend are not built yet.
- **Postgres init scripts run once per volume:** `docker/postgres/init/01-create-notification-db.sql` runs only when the `postgres_data` volume is created empty.
- **Manual `.env` setup:** `docker compose up -d` fails unless `.env` exists in the repository root (copied from `.env.example`), because `docker-compose.yml` intentionally forbids hardcoded credential fallbacks.

## Future Improvements

- Add Redis-backed rate limiting on `POST /api/v1/auth/login` and token revocation or refresh-token rotation if sessions grow longer.
- Switch from HS256 to RS256/EdDSA with JWKS if multiple microservices need independent stateless token verification.
- Add TLS termination in front of `account-service` and `frontend` for non-localhost environments.
- Add Kafka, OpenSearch, `notification-service`, and `frontend` to `docker-compose.yml` within the 8 GB RAM budget.
