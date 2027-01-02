# Voltr Finance

Voltr Finance tracks personal and household finances in PostgreSQL. It stores transactions, categories, monthly budgets, recurring bills, accounts, pockets, pay, and a free-to-spend cash position. One Go server provides a versioned JSON API and a read-only web dashboard. A standalone CLI (`voltr-finance`) calls the API for direct use and for Voltio.

## Where to read next

- [docs/architecture/overview.md](docs/architecture/overview.md) describes how the system works today, with a page for each part.
- [docs/vision.md](docs/vision.md) explains why the project exists and what it does not do.
- [docs/roadmap.md](docs/roadmap.md) lists remaining work, with plans in [docs/plans/](docs/plans/).
- [docs/adr/](docs/adr/) records design decisions and their reasons.
- [GLOSSARY.md](GLOSSARY.md) defines the project terms.

## Run

You need Go 1.25 or newer and Docker or Podman for local PostgreSQL 17. You do not need Node. The `go.mod` file pins `templ` as a Go tool, and `scripts/install-tailwind.sh` downloads a checksum-verified Tailwind CLI into `.tools/tailwindcss`.

Start the local database, run migrations, and launch the API on port 8080:

```sh
cp .env.example .env
# Replace VOLTR_API_KEY and DB_PASSWORD before sharing the environment.
docker compose up --build
```

Use the Makefile targets for local dashboard work:

```sh
make generate                   # Run templ and build minified CSS.
make dev                        # Run templ watch, Tailwind watch, and air.
make verify-generated           # Confirm committed *_templ.go and CSS have no diff.
```

Build the CSS before running Go tests because `internal/webui` embeds `internal/webui/assets/dist/app.css`:

```sh
make css
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
```

PostgreSQL adapter integration tests skip unless you set `VOLTR_INTEGRATION_TEST=1` and `DATABASE_URL`:

```sh
VOLTR_INTEGRATION_TEST=1 \
DATABASE_URL="postgres://voltr:voltr@127.0.0.1:5432/voltr_finance?sslmode=disable&search_path=transactions" \
go test -count=1 -v ./internal/postgres/...
```

Database migrations live in `db/migrations/` as dbmate files for the `transactions` schema. Run `sqlc generate` after you edit `internal/database/query.sql`.

### Server environment variables

| Variable | Default | Purpose |
| --- | --- | --- |
| `VOLTR_API_KEY` | required | Bearer key that protects all `/v1` routes. Startup fails if empty. |
| `VOLTR_API_ADDRESS` | `:8080` | HTTP listen address. |
| `VOLTR_UI_DEFAULT_USER_ID` | required | Default personal user ID on the dashboard. Must be a positive integer. |
| `VOLTR_UI_DEFAULT_HOUSEHOLD_ID` | required | Default household ID on the dashboard. Must be a positive integer. |
| `TZ` | system (`America/Toronto` in Compose) | IANA timezone for dashboard month boundaries and rendered dates. |
| `DB_USER` | required | PostgreSQL user name. |
| `DB_PASSWORD` | required | PostgreSQL password. |
| `DB_HOST` | required | PostgreSQL host name. |
| `DB_PORT` | `5432` | PostgreSQL port. |
| `DB_NAME` | required | PostgreSQL database name. |
| `DB_POOL_SIZE` | `5` | Maximum pgx pool size. |
| `DB_MIN_POOL_SIZE` | `0` | Minimum pgx pool size. |

## CLI

Build the CLI from the repository root:

```sh
go build -trimpath -o /tmp/voltr-finance ./cmd/cli
```

The CLI never connects to PostgreSQL. It reads strict JSON configuration from `--config`, `VOLTR_CONFIG`, or `~/.config/voltr-finance/config.json`, in that order. Non-empty `VOLTR_API_URL`, `VOLTR_API_KEY`, `VOLTR_USER_ID`, and `VOLTR_HOUSEHOLD_ID` values override the file. See [docs/architecture/cli.md](docs/architecture/cli.md) for all commands.

## Deploy

### Server on Nautilus

Voltr Finance runs on Nautilus as the container `svc-voltr-finance-api` through `docker-compose.prd.yml`. It connects to the shared `postgres-network` and `traefik_proxy` networks, and reads secrets from `.env`.

- **Dashboard.** Available at `https://finance.nautilus.voltr.org` behind the Traefik `authelia@file` middleware.
- **API.** Available at `https://finance-api.nautilus.voltr.org/v1` with bearer key authentication. This hostname does not expose dashboard routes.
- **Health.** Available at `/live` inside the container only, with no authentication.

Run migrations before you deploy API or CLI changes that depend on a new schema:

```sh
docker compose -f docker-compose.prd.yml --profile migrate run --rm migrate
docker compose -f docker-compose.prd.yml up -d --build
```

### CLI on Bebop

Voltio runs on Bebop as the systemd user service `voltio-gateway` and calls `/usr/local/bin/voltr-finance` inside its sandbox. Its configuration file lives in `~/.voltio/workspace/.config/voltr-finance/` without the API key. The sandbox injects `VOLTR_API_KEY` only for requests to `finance-api.nautilus.voltr.org`.

Install an updated CLI binary on Bebop after you deploy matching API changes:

```sh
go build -trimpath -o /tmp/voltr-finance ./cmd/cli
sudo install -m 0755 /tmp/voltr-finance /usr/local/bin/voltr-finance
voltr-finance --help
```
