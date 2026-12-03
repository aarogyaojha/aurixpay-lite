# AurixPay Lite

**TL;DR:** AurixPay Lite is a digital-payments monorepo targeting Go microservices, a Vue 3 frontend, PostgreSQL, Redis, Kafka, and OpenSearch on a lean local Docker setup. Currently only Step 1 (infrastructure compose baseline, PostgreSQL schema migrations, and `account-service` Go module init) is implemented; application services and UI are Planned.

## Prerequisites

- Docker with the Docker Compose plugin (`docker compose`)
- Go (`1.27+` tested locally; any modern Go toolchain matching `go.mod`)
- Node.js LTS (Planned, for `frontend/` in later steps)
- Git

## Quick Start

1. Copy the environment template (never commit `.env`):

   ```bash
   cp .env.example .env
   ```

2. Start PostgreSQL and Redis:

   ```bash
   docker compose up -d
   ```

3. Verify containers are healthy:

   ```bash
   docker compose ps
   ```

4. Stop services (add `-v` to wipe database volumes so Postgres init scripts can re-run):

   ```bash
   docker compose down
   ```

## Repository Layout

```text
aurixpay-lite/
├── .env.example                                  # Placeholder env vars for local Compose
├── .gitignore                                    # Ignores .env, certs, logs, build outputs, IDE & AI files
├── docker-compose.yml                            # Compose stack (postgres:16-alpine, redis:7-alpine)
├── docker/
│   └── postgres/
│       └── init/
│           └── 01-create-notification-db.sql     # Creates notification_db on first Postgres boot
├── docs/                                         # Project documentation
├── frontend/                                     # Planned: Vue 3 web application
└── services/
    ├── account-service/
    │   ├── go.mod                                # Initialized Go module (no Go source yet)
    │   └── migrations/
    │       ├── 000001_init.up.sql                # Initial account_db schema, indexes, and comments
    │       └── 000001_init.down.sql              # Reverts 000001_init.up.sql
    └── notification-service/                     # Planned: Kafka consumer and notification worker
```

## Status Checklist

### Required Features

- [ ] Customer and staff authentication (Planned)
- [ ] Account balance and profile lookup (Planned)
- [ ] Saved beneficiary management (Planned)
- [ ] Fund transfers with concurrency-safe balance debit and unique reference (Planned)
- [ ] Rule-based transfer flagging and staff review/approval workflow (Planned)
- [ ] Transaction history, filtering, and search via OpenSearch (Planned)
- [ ] Asynchronous transfer and review notifications via transactional outbox and Kafka (Planned)

### Technical Requirements

- [ ] Go backend services (`account-service` module initialized; HTTP handlers, business logic, and `notification-service` Planned)
- [ ] Vue 3 frontend (Planned)
- [ ] PostgreSQL schema and migrations (`000001_init` created; automated migration runner Planned)
- [ ] Redis integration for caching and rate limiting (`redis:7-alpine` in Compose; client integration Planned)
- [ ] Kafka event streaming and outbox relay (Planned)
- [ ] OpenSearch indexing and search queries (Planned)
- [ ] Docker Compose lean setup for 8 GB RAM (`postgres` and `redis` configured with `mem_limit`; remaining services Planned)
- [ ] Automated unit and integration tests (Planned)

## Test Credentials

Planned, added in later steps.

## Running Tests

Planned, added in later steps.

## Documentation

- [Contributing Standards](docs/CONTRIBUTING.md)
- [Architecture Overview (Draft)](docs/architecture.md)
- [Database Reference](docs/database.md)
- [Architecture Decisions](docs/decisions.md)
- [Development Log](docs/development-log.md)
- [Notes, Assumptions, and Limitations](docs/NOTES.md)
