# Notes, Assumptions, and Limitations

**TL;DR:** Captures verified baseline assumptions, current limitations, and future improvements as of Step 1. Only facts true of the current repository state are listed.

## Assumptions

- **Single currency (`NPR`):** `accounts.currency` defaults to `'NPR'`, and `transactions` has no currency conversion or multi-currency columns.
- **Dummy local users only:** The system is a hiring-task prototype with local `customer` and `staff` records in `users`; there is no integration with external identity providers.
- **No real bank integration:** Beneficiaries and transfers are simulated inside `account_db` with no external banking rails, clearing networks, or payment gateways.
- **Local Docker Compose environment:** Services are configured to run on a single 8 GB RAM development laptop with ports bound to `127.0.0.1`.

## Known Limitations

- **Infrastructure-only state:** Only PostgreSQL, Redis, `000001_init` SQL migrations, and `services/account-service/go.mod` exist right now; Go services, Vue frontend, Kafka, and OpenSearch are not built yet.
- **Manual migration execution:** Migrations are currently applied manually via `psql` inside the Postgres container (`docker compose exec -T postgres psql ...`); automated migration execution on startup or via CLI is Planned.
- **Postgres init scripts run once per volume:** `docker/postgres/init/01-create-notification-db.sql` runs only when the `postgres_data` volume is created empty.
- **Manual `.env` setup:** `docker compose up -d` fails unless `.env` exists in the repository root (copied from `.env.example`), because `docker-compose.yml` intentionally forbids hardcoded credential fallbacks.
- **No automated test suite yet:** No Go unit/integration tests or frontend tests exist in Step 1.

## Future Improvements

- Add an automated migration step (using `golang-migrate` CLI or embedded Go migrations) so schema updates do not depend on manual `psql` commands.
- Add Kafka and OpenSearch services to `docker-compose.yml` with strict memory limits tuned for the 8 GB RAM budget.
- Add multi-currency support and automated reconciliation jobs if requirements expand beyond the single-currency `NPR` prototype.
