# Architecture: the CLI

`voltr-finance` (`cmd/cli/`, `internal/cli/`) is a standalone Kong client for the Voltr Finance `/v1` REST API. It calls the server through `internal/restclient`, never connects to PostgreSQL, and imports no server application packages. Commands print JSON by default, and support `--format text`, `compact`, or `csv` where noted.

## Configuration

The CLI checks configuration paths in this order:

1. `--config /path/to/config.json`
2. `VOLTR_CONFIG`
3. `$HOME/.config/voltr-finance/config.json`

```json
{
  "api": {
    "baseUrl": "https://finance-api.nautilus.voltr.org",
    "apiKey": "replace-with-a-secret"
  },
  "defaults": {
    "userId": 4,
    "householdIds": [1]
  }
}
```

- Non-empty `VOLTR_API_URL` and `VOLTR_API_KEY` values override `api.baseUrl` and `api.apiKey`.
- `VOLTR_USER_ID` overrides `defaults.userId`. This default applies to `transactions create`, `transactions delete`, `transactions restore`, `budgets get` (when neither owner flag is given), and all cash commands.
- `VOLTR_HOUSEHOLD_ID` (comma-separated) overrides `defaults.householdIds` for cash commands.
- Help commands (`--help`, `-h`, `help`) run without loading configuration.

## Exit status

- `0`: complete success, including `cash position` returning `status: "needs_update"`.
- `2`: usage or validation error, client-side 4xx error (except `401` and `403`), or one or more failed items in a bulk command. Bulk commands print the complete `succeeded` and `failed` arrays before exiting `2`.
- `1`: configuration, authentication (`401` or `403`), transport, server (`5xx`), or unexpected failure.

## Dates, times, and money

- Write money as exact decimal strings like `1234.56` with up to two decimal places and no `$` or commas.
- Pass either `--on YYYY-MM-DD` (stored at noon `America/Toronto`) or `--at RFC3339` (exact instant) on transactions, never both.
- `transactions list --from-date` and `--to-date` accept either `YYYY-MM-DD` (full `America/Toronto` day) or `RFC3339`.
- Cash commands use `America/Toronto` calendar days (`YYYY-MM-DD`) and month boundaries. Prefer `--at` over `--on` on an account's opening day to avoid ambiguity.
- Select accounts, pay sources, bills, and costs by case-insensitive name (including `Parent/Pocket`) or by numeric ID.

## Commands

### `transactions`

- `create` (`--amount`, `--on` or `--at`, `--description`, `--notes`, `--category`, `--author-id`, `--household-id`, `--account`, `--budget-month`)
- `create-bulk` (`--input` file or stdin; JSON `{"transactions":[...]}`)
- `get` (`--ids 1,2,3`, `--format compact`, `--include-deleted`)
- `list` (`--author-id`, `--household-id`, `--account`, `--from-date`, `--to-date`, `--search`, `--include-deleted`, `--only-deleted`, `--sort transaction_date|created_at|amount|id`, `--order asc|desc`, `--limit`, `--offset`, `--format csv`)
- `update` (`--id`, field flags, and `--clear-description`, `--clear-notes`, `--clear-category`, `--clear-household-id` or `--clear-household`, `--clear-account`, `--clear-budget-month`, sent as explicit JSON `null`)
- `update-bulk` (`--input` file or stdin; omit a field to keep it, set it to `null` to clear it)
- `delete` (`--ids`, `--reason`, `--deleted-by-user-id`) soft-deletes transactions
- `restore` (`--ids`, `--restored-by-user-id`) restores soft-deleted transactions

### `users`, `households`, and `categories`

- `users`: `create`, `update`, `get`, `list`, and `resolve` (`--user-id` or `--name`).
- `households`: `get` (`--id` or `--name`), `list`, and `users` (`--household-id`).
- `categories`: `create <name> [--code] [--description]`, `list [--include-inactive]`, `rename <code> <name>`, and `deactivate <code>`.

### `budgets`

- `get --month YYYY-MM [--household-id | --user-id] [--create]` reads a budget by default. With `--create`, it calls `POST /v1/budgets/monthly` directly to ensure the month exists.
- `report <budget-id> [--format text]` prints manual lines, recurring bills grouped by category, unmapped spending, and manual, bills, and combined totals.
- `lines add|update|delete` manages manual budget lines (`--name`, `--amount`, `--categories`, `--sort-order`, `--reason`, `--by`; `--by` defaults to `cli`).
- `move --budget <id> --from <line> --to <line> --amount <amt> [--reason] [--by]` moves allocation between two lines without changing the total or dropping a line below actual spending.
- `changes --budget <id> [--format text]` lists immutable budget history, newest first.

### `cash`

- `position [--projection] [--format text]` prints the current-month free-to-spend summary, warnings, `chequingBreakdown`, and `suggestedTransfers`, or prints `needs_update` reasons with `fix` commands. Add `--projection` to include all 42 daily points.
- `reviewed --through YYYY-MM-DD` records that all transactions through that date are entered.
- `settings` and `settings set` read or update `--cushion-amount`, `--upcoming-costs-days`, `--transactions-stale-after-days`, `--bank-check-every-days`, `--auto-save-min-interval-months`, and `--auto-save-min-amount`.

### `accounts` and `transfers`

- `accounts add <name> --kind chequing|card|savings|investment [--balance] [--payment-day]` or `--pocket-of <parent>`
- `accounts edit <account> [--name] [--payment-day]`
- `accounts list`, `accounts history <account>`, and `accounts close <account> --on YYYY-MM-DD`
- `accounts check <name=amount>... [--as-of ...]` compares bank readings against derived balances.
- `accounts accept <account> --reason <text>` (or `--undo`) accepts a check difference as an adjustment.
- `transfers add <amount> --from <account> --to <account> [--on|--at] [--preview] [--format text]` logs card payments or moves between accounts and pockets. `--preview` shows pocket and next-month impact without saving.
- `transfers list [--account]` and `transfers delete <id>`.

### `pay`

- `sources add <name> --frequency <freq> --anchor YYYY-MM-DD (--salary <amt> | --net <amt>)` and `sources end <name> --last YYYY-MM-DD`
- `salary set <amt> --from YYYY-MM-DD [--note]` and `salary list`
- `payroll show`, `payroll set [--retirement-percent] [--retirement-from] [--tax-at-source] [--withholding-scale]`, `payroll match <tiers...>`, and `payroll deduction set <name> <amt>`
- `list --from YYYY-MM-DD --to YYYY-MM-DD` and `load --input <file>` (CSV or JSON schedule)
- `receive <date> --amount <amt> [--on|--at] [--gross]`, `undo <date>`, and `waiting <date>`

### `recurring` and `costs`

- `recurring suggest` detects candidate recurring charges from past transactions without adding them.
- `recurring add <name> --amount <amt> --due YYYY-MM-DD [--every ...] [--subscription] [--rough] [--category] [--personal|--household-id] [--from-account] [--statement-pattern] [--next-month-budget] [--pocket] [--save-up|--no-save-up] [--save-from]`
- `recurring list [--format text]`, `price <name> <amt> --from YYYY-MM-DD`, `edit`, and `end <name> --last YYYY-MM-DD`
- `recurring link|unlink|skip|change|undo <name> <due-date> ...`
- `costs add|edit|end|list|upcoming|link|unlink|skip|change|undo` manages one-off planned costs with the same occurrence workflow.
