# Finance dashboard

The read-only monthly dashboard is served at `https://finance.homelab.voltr.org/`. The canonical URL includes `month=YYYY-MM`; optional `userId` and `householdId` query parameters select bookmarkable report owners. Missing monthly budgets are shown as empty states and are never created by the UI.

Manual budget lines track variable spending caps separately from recurring bills. Recurring bills due in the selected budget month (respecting `budgetMonthOffset`) are always grouped by category in a dedicated **Recurring bills** section under each owner's scope — never attached inside manual budget lines, even when a manual budget line shares the same category. Transactions matched to recurring bills are excluded from manual budget line actuals and unmapped spending. Scope and combined summaries show both the combined monthly totals and the budgets-vs-recurring-bills split whenever recurring bills exist in that month.

## Cash position

For the current month, a compact cash hero strip above the budgets shows the selected user's free to spend amount, what limits it, chequing balance, cards owed, and unbudgeted cash, with a collapsed notes drawer when caveats exist. When the cash position is ready, two zero-JS URL tabs (`?tab=budgets`, default omitted from the canonical URL, and `?tab=cash`) switch between the monthly **Budgets** view and **Cash & Forecast** (accounts with savings/pockets not counted, itemized free to spend breakdown, upcoming payments, and 6-week projected chequing chart). It covers the households the selected user belongs to, whichever household is on screen. Other months have no cash panel or tabs.

While something is missing or out of date the panel shows no figures, only what to do. If the position cannot be loaded, the panel says so and the rest of the page renders. Like the rest of the dashboard it is view-only; accounts, pay, bills and planned costs are recorded with the CLI.

## Access and trust boundary

Traefik BasicAuth protects the complete human-facing hostname. Set `VOLTR_UI_BASIC_AUTH_USERS` through deployment secret configuration to a bcrypt/MD5/SHA1-formatted Traefik users value; never commit credentials. BasicAuth grants installation-wide read access. Its username is not an application identity and does not select or authorize a finance owner.

The JSON API has a separate boundary at `https://finance-api.homelab.voltr.org/v1`: application bearer authentication remains authoritative there. The API hostname does not expose dashboard paths, and the UI does not call the API or require its bearer key. `/live` is reserved for the container-local health check.

Browser writes are intentionally excluded. Adding them requires a separate design for application authentication, durable audit identity, per-owner authorization, and CSRF protection; Traefik BasicAuth alone is insufficient.

## Configuration

The server requires positive `VOLTR_UI_DEFAULT_USER_ID` and `VOLTR_UI_DEFAULT_HOUSEHOLD_ID` values. Explicit query overrides that identify missing owners return a safe `404` rather than silently reverting to these defaults.

Set `TZ=America/Toronto` (or another IANA timezone) to define the current calendar month and rendered dates. Production includes IANA timezone data. Monetary values are presented consistently as `en-CA` CAD; no conversion or mixed-currency behavior is implied.

## Local development

Install no Node runtime. The project pins templ through Go's tool directive and downloads a checksum-verified standalone Tailwind executable.

```bash
make templ             # regenerate committed *_templ.go files
make css               # build production CSS
make generate          # run both generators
make dev               # templ watch + Tailwind watch + Air
make verify-generated  # verify committed templ output
```

Local Compose defaults the owner IDs to `1` and timezone to `America/Toronto`; override them through environment variables when your seed data differs. Compiled CSS and `.tools/tailwindcss` are generated artifacts and are not committed.

JetBrains Mono is committed under `internal/webui/assets/fonts/` (SIL Open Font License) and served from the same origin, so the dashboard makes no third-party requests. Only the Latin subset is included; other scripts fall back to the system monospace font.
