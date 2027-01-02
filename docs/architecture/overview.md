# Architecture: overview

This document describes what exists today and how the parts connect. Each area has its own page: [API](api.md), [cash position](cash.md), [dashboard](dashboard.md), and [CLI](cli.md). Planned work is in [the roadmap](../roadmap.md). Project terms are in [GLOSSARY.md](../../GLOSSARY.md), and design decisions are in [docs/adr/](../adr/).

## The pieces

Voltr Finance is a Go 1.25 module (`rdmm404/voltr-finance`) over PostgreSQL 17. It builds two binaries:

- **API and dashboard server (`cmd/api/`).** This is the only production process that connects to PostgreSQL and runs finance use cases. It serves the bearer-authenticated JSON API under `/v1`, the read-only web dashboard at `/`, and an unauthenticated container-local liveness check at `/live`.
- **CLI (`cmd/cli/`).** Installed as `voltr-finance`, this standalone Kong client talks to `/v1` through `internal/restclient`. It never connects to PostgreSQL and imports no server application packages.
- **Application features (`internal/app/*`).** These packages hold domain models, rules, validation, and outbound repository ports for `transactions`, `users`, `households`, `categories`, `budgets`, `cash`, and `payroll`, plus shared `errors` and `patch` packages.
- **HTTP adapters (`internal/httpapi/*`, `internal/webui/`, `internal/server/`).** These packages translate between HTTP and application services.
- **Wire contracts and REST client (`internal/api/`, `internal/restclient/`).** These packages define the `/v1` routes and JSON payloads shared by HTTP handlers and the CLI.
- **PostgreSQL adapters (`internal/postgres/*`, `internal/database/sqlc/`).** These packages implement repository ports with `pgx/v5` and `sqlc`-generated queries over the `transactions` schema.

## How a request travels

```text
Browser -> Traefik (Authelia) -> webui handlers -> application services -> ports -> Postgres/sqlc
CLI     -> HTTPS (Bearer key) -> /v1 handlers   -> application services -> ports -> Postgres/sqlc
```

`internal/server/router.go` sends `/live`, `/v1`, and `/v1/*` to the API mux (where `/v1` requires bearer authentication) and sends all other paths to the web UI mux.

## Who owns what

Voltr Finance uses feature-oriented hexagonal architecture with inward dependencies ([ADR 0001](../adr/0001-hexagonal-api-and-thin-cli.md)):

- `internal/app/*` imports no HTTP, CLI, wire contract, `pgx`, or `sqlc` packages. Each feature defines the narrow repository interfaces its use cases need.
- `internal/postgres/*` translates `sqlc` rows, `pgx` types, and database constraint errors into application models and typed errors (`internal/app/errors`). The PostgreSQL adapters own transaction boundaries, row locks, and repeatable-read report snapshots.
- `internal/api` does not import `internal/app/*`. Handlers and `internal/restclient` map explicitly between wire types and application models.
- `internal/webui` calls narrow read-only interfaces on the budget, user, household, and cash services inside the same process. It never calls `/v1`.

## Data model

All tables live in the `transactions` schema in PostgreSQL 17. Database migrations live in `db/migrations/` as dbmate files, and `db/schema.sql` holds the schema dump. Connection pools set `search_path=transactions`.

- **Core ledger.** `users`, `household`, `household_user`, `category`, and `transaction`.
- **Budgets.** `budget`, `budget_line`, `budget_line_category`, and `budget_change`.
- **Accounts and cash.** `account`, `account_reading`, `account_adjustment`, `account_transfer`, `transaction_checkpoint`, and `cash_settings`.
- **Pay and payroll.** `income_source`, `payroll`, `salary_rate`, `match_tier`, `pay_deduction`, and `paycheque`.
- **Recurring bills and planned costs.** `planned_cost`, `planned_cost_price`, `planned_cost_occurrence`, `planned_cost_payment`, and `planned_cost_unlinked`.

Migrations have dropped the old Discord and LLM tables (`llm_session`, `llm_message`), chat identity columns (`discord_id`, `telegram_id`, `phone_number`, `whatsapp_id`, `guild_id`), `budget_line.recurring_amount`, and `transaction.transaction_id` (the old content hash).

## Where it runs

- **Server.** Runs on Nautilus as `svc-voltr-finance-api` (`docker-compose.prd.yml`) on the shared `postgres-network` and `traefik_proxy` networks. Traefik routes `https://finance.nautilus.voltr.org` to the dashboard behind `authelia@file`, and routes `https://finance-api.nautilus.voltr.org/v1` to the bearer-authenticated API.
- **CLI.** Installed at `/usr/local/bin/voltr-finance` on Bebop for Voltio, and built locally for direct use.
- **Shutdown.** `cmd/api` handles `SIGINT` and `SIGTERM` with a 10-second HTTP shutdown timeout before closing the PostgreSQL pool.

## Tests and CI

`.github/workflows/ci.yml` runs three jobs on pushes and pull requests:

- **`verify`.** Confirms `go tool templ generate` leaves no diff, builds `internal/webui/assets/dist/app.css` twice to verify reproducibility, runs `go test -count=1 ./...` and `go vet ./...`, builds `./cmd/api` and `./cmd/cli`, and runs `git diff --check`.
- **`race`.** Builds CSS and runs `go test -race -count=1 ./...`.
- **`postgres-integration`.** Starts PostgreSQL 17, runs dbmate migrations through `db/init.sh`, and runs `go test -count=1 -v ./internal/postgres/...` with `VOLTR_INTEGRATION_TEST=1`.

The cash package includes simulation tests in `internal/app/cash/simtest` and an end-to-end test from the CLI through `restclient` to `httpapi/cash`.

## What is not built

- Goals, long-term forecasts, and saved scenarios. These live on the unmerged `overhaul/forecast` branch; see [plans/forecast-and-goals.md](../plans/forecast-and-goals.md).
- Automatic bank sync through SimpleFIN. See [plans/simplefin-sync.md](../plans/simplefin-sync.md).
- Browser writes, per-user authentication and authorization, and scoped API keys.
- Multi-currency storage or conversion. All amounts are CAD.
