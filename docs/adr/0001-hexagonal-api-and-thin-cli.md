---
status: accepted
---

# Hexagonal Go API as sole database gateway, with a thin REST CLI

Voltr Finance previously had two separate database binaries: a Discord and Genkit agent bot, and a CLI wired directly to PostgreSQL through one service that exposed `sqlc` and `pgx` types. One Go server (`cmd/api`) now owns all finance use cases and PostgreSQL access, and a standalone CLI (`cmd/cli`) calls `/v1` through `internal/restclient`.

Feature packages under `internal/app/*` (`transactions`, `users`, `households`, `categories`, `budgets`, `cash`, and `payroll`) hold domain logic and import no HTTP, CLI, wire contract, `pgx`, or `sqlc` packages. PostgreSQL adapters (`internal/postgres/*`) implement narrow repository ports and own transaction boundaries, row locks, and repeatable-read report snapshots. HTTP handlers (`internal/httpapi/*`) and the REST client share wire contracts in `internal/api`.

## Consequences

- `cmd/api` is the only runtime process that connects to PostgreSQL, which simplifies connection pooling, invariants, and deployment.
- The CLI runs anywhere (including inside Voltio's sandbox on Bebop) with HTTPS access to `/v1` and no database credentials.
- New inbound adapters, such as the web dashboard or bank-sync jobs, call application services directly without duplicating business rules.
- Mapping between `internal/api` wire types and `internal/app/*` models adds some boilerplate, which keeps external JSON contracts decoupled from domain models.
- The removed Discord and Genkit bot stays out of this repository, and assistant behavior lives in Voltio.

## Considered options

- **Keep direct PostgreSQL access in the CLI.** Simpler on one host, but it requires database network access and credentials wherever the CLI or assistant runs, and it duplicates composition.
- **Wrap `sqlc` queries one-for-one behind a generic repository.** Keeps persistence-shaped services and leaks transaction mechanics into domain code.
- **Share application structs directly as JSON wire types.** Needs less mapping, but couples the `/v1` contract to internal refactors and forces the CLI to import server packages.
