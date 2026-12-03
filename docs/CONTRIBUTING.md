# Contributing to AurixPay Lite

**TL;DR:** Follow strict documentation, comment, commit, and verification standards across every build step. Every document starts with a short TL;DR, describes only what currently exists (marking future work as Planned), and avoids em dashes.

## Documentation Standards

- Start every Markdown document with a 2 to 4 line `TL;DR`.
- Describe only what is implemented and verified right now. Label any unbuilt service, endpoint, store, or test workflow as `Planned`.
- Do not use em dashes anywhere in documentation, SQL comments, or code comments.
- Do not commit `AGENTS.md`, `GEMINI.md`, `.agent/`, or any other AI instruction files.
- Keep [architecture.md](architecture.md) concise (about 2 pages).
- Update [README.md](../README.md) and relevant `docs/` files in the same step as the code changes.
- Add an entry to [development-log.md](development-log.md) for every build step with two sections:
  - **Summary** (3 to 5 lines).
  - **Details** (what was built, why, commands run, verification output, and gotchas).

## Code Comment Standards

### Go

- Place a package comment on every package.
- Place a doc comment on every exported identifier, starting with the identifier's exact name.
- Explain **why** (row-level locking, cache invalidation, outbox atomicity, security boundaries, edge cases), not what the code obviously does.
- Never leave commented-out code or noise comments.

### Vue and TypeScript

- Add a header comment on every component, composable, and store explaining its purpose.
- Add JSDoc comments on `props`, `emits`, and exported functions.
- Follow the same WHY-over-WHAT rule; avoid restating template structure or trivial assignments.

### SQL and Migrations

- Include `COMMENT ON TABLE` for every table and `COMMENT ON COLUMN` for key or non-obvious columns in migration files.
- Add a SQL reason comment directly above every `CREATE INDEX` statement explaining what query pattern it supports.

## Commit Standards

- Use Conventional Commits: `feat`, `fix`, `docs`, `test`, `chore`, `refactor`.
- Keep one logical change per commit.
- Never commit `.env`, secrets, certificates, or local AI instruction files; only `.env.example` belongs in git.

## Definition of Done per Step

A build step is complete only when all four items are satisfied:

1. **Code:** Implemented cleanly with required comments and no out-of-scope additions.
2. **Tests:** Relevant tests or schema/runtime checks pass after the final edit.
3. **Docs:** `README.md`, `docs/development-log.md`, and affected reference docs are updated.
4. **Verification output:** Exact commands run and observed outputs are recorded in `docs/development-log.md`.
