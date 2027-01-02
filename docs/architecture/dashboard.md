# Architecture: the dashboard

The dashboard (`internal/webui/`) is a read-only, server-rendered HTML interface built into the same Go binary as `/v1`. It is served at `https://finance.nautilus.voltr.org/`. Handlers call narrow read-only interfaces on the budget, user, household, and cash services directly. The dashboard never calls `/v1` and performs no writes ([ADR 0003](../adr/0003-server-rendered-templ-without-node.md)).

## URL state and tabs

`GET /` is the single dashboard route and accepts bookmarkable query parameters:

- `month=YYYY-MM` is required in the canonical URL. Requests without `month` redirect (`303 See Other`) to the current calendar month in process-local `TZ` (`America/Toronto` in Compose). Opening a month with no budget shows an empty state and never creates a budget.
- `userId` and `householdId` select the personal and household scopes. They default to `VOLTR_UI_DEFAULT_USER_ID` and `VOLTR_UI_DEFAULT_HOUSEHOLD_ID`. Explicit IDs that do not exist return `404` instead of falling back to defaults.
- `tab` switches between `budgets` (default, omitted from the canonical URL) and `cash` when viewing the current month and the cash position is ready. Other months have no cash panel or tabs.

## Views

### Monthly budgets (`tab=budgets`)

- **Cash hero strip (current month only).** Shows the selected user's `freeToSpend`, what limits it, chequing balance, cards owed, and unbudgeted cash, plus a collapsed notes drawer for warnings. When `status` is `needs_update`, the strip hides all figures and shows only the blockers and CLI commands to run. If loading the cash position fails, the panel reports the error and the rest of the page still renders.
- **Combined, personal, and household summaries.** Headline totals include both mapped and unmapped spending (`total spent = mapped actual + unmapped actual`; uncategorized spending is a subset of unmapped and is not counted twice). When recurring bills exist in the month, summaries show both the combined totals and the manual-budgets versus recurring-bills split.
- **Manual budget lines and recurring bills.** Manual budget lines show variable spending caps with `<details>/<summary>` transaction lists. Recurring bills due in the selected budget month (respecting `budgetMonthOffset`) appear in a dedicated **Recurring bills** section grouped by category under each owner's scope, never inside manual line actuals.
- **Unmapped spending.** Shown explicitly alongside uncategorized totals.

`DetailedMonthlyReport` loads the budget, lines, mappings, mapped transactions, and unmapped transactions in one read-only PostgreSQL transaction with repeatable-read isolation. Every in-scope transaction appears once.

### Cash & Forecast (`tab=cash`)

Shown for the current month when the cash position is ready, covering all households the selected user belongs to:

- Accounts list, including savings and pockets that do not count toward free to spend.
- Itemized `chequingBreakdown` showing where every dollar in chequing is assigned.
- Upcoming payments and suggested transfers.
- **6-week projected chequing chart (`internal/webui/chart.go`).** A server-rendered SVG step line using percentage coordinates with no JavaScript. It plots zero, the cushion line, the next card payment marker, and the lowest projected point.

## Templates, styling, and assets

- **Templates.** Authored in `internal/webui/*.templ` and compiled into committed `*_templ.go` files with `go tool templ generate`. View models (`viewmodels.go`) hold display-ready CAD strings, canonical URLs, and semantic states (`normal`, `warning`, `danger`). Templates perform no arithmetic or money parsing.
- **Styling.** Tailwind CSS builds through a version- and SHA-256-pinned standalone executable (`scripts/install-tailwind.sh` installs `.tools/tailwindcss`) into `internal/webui/assets/dist/app.css`. The build uses no Node runtime or JS bundler. Compiled CSS is not committed; CI and the `Dockerfile` `frontend` stage build it reproducibly.
- **Assets.** `app.css` and Latin-subset JetBrains Mono fonts (`internal/webui/assets/fonts/*.woff2`, SIL OFL) are embedded with `//go:embed` and served from `/assets/` and `/assets/fonts/` with `Cache-Control: public, max-age=3600`. The dashboard makes no third-party requests.
- **Formatting.** Monetary values format as `en-CA` CAD. Dates use `TZ`, and the production image installs `tzdata`.

## Access and trust boundary

In production (`docker-compose.prd.yml`), Traefik routes `finance.nautilus.voltr.org` (excluding `/v1` and `/live`) through `authelia@file`. Authelia grants installation-wide read access and does not map to a Voltr user ID; `userId` and `householdId` remain query parameters. Browser writes stay disabled until application authentication, per-owner authorization, audit identity, and CSRF protection are designed ([ADR 0002](../adr/0002-single-bearer-key-and-authelia-ui.md)).
