# Voltr Finance CLI

`voltr-finance` is a standalone client for the authenticated Voltr Finance REST API. It never connects to PostgreSQL. Commands emit JSON unless a command explicitly supports compact or CSV output.

## Install

Build from the repository root:

```bash
go build -o /tmp/voltr-finance ./cmd/cli
```

The Dockerfile also provides a `cli` target containing `/usr/local/bin/voltr-finance`.

## Configuration

The CLI reads a strict JSON config. Config-path precedence is:

1. `--config /path/to/config.json`
2. `VOLTR_CONFIG`
3. `$HOME/.config/voltr-finance/config.json`

```json
{
  "api": {
    "baseUrl": "https://finance-api.homelab.voltr.org",
    "apiKey": "replace-with-a-secret"
  },
  "defaults": {
    "userId": 4,
    "householdIds": [1]
  }
}
```

`defaults` is optional. It is used by the cash commands (`cash`, `accounts`,
`balances`, `pay`, `costs`) and by `goals`, `forecast`, `scenarios` and
`plan`.

Non-empty `VOLTR_API_URL` and `VOLTR_API_KEY` values override the corresponding file settings. Production API clients should migrate from the previous API hostname to `https://finance-api.homelab.voltr.org`; the human dashboard hostname is not an API endpoint. Use HTTPS outside trusted local development; bearer credentials are sent on every finance request. Help commands do not require configuration.

Examples below use:

```bash
VOLTR="/tmp/voltr-finance --config /tmp/voltr-finance.json"
```

## Exit status and bulk results

- `0`: complete success
- `2`: usage/validation error or one or more failed bulk items
- `1`: configuration, authentication, transport, server, or unexpected failure

Bulk commands always print the complete `succeeded` and `failed` arrays before returning exit status `2` for item failures.

## Transactions

Transaction author selectors are `--author-id`, `--author-discord-id`, `--author-telegram-id`, `--author-phone-number`, and `--author-whatsapp-id`. Creates require exactly one author selector. Updates require exactly one only when changing the author.

Create a transaction:

```bash
$VOLTR transactions create \
  --amount 42.50 \
  --transaction-date 2026-05-05T14:30:00-04:00 \
  --description "Groceries" \
  --notes "Costco" \
  --category groceries \
  --author-telegram-id "123456789" \
  --household-id 1
```

`--household-id` is optional. Omit it to create a personal transaction owned by
the selected author; include it to create a household transaction.

```bash
$VOLTR transactions create \
  --amount 18.00 \
  --transaction-date 2026-05-05T14:30:00-04:00 \
  --description "Personal purchase" \
  --author-telegram-id "123456789"
```

Negative amounts represent credits and can use either `--amount -12.34` or
`--amount=-12.34`.

Create transactions in bulk from a file, or omit `--input` to read from stdin:

```bash
$VOLTR transactions create-bulk --input /tmp/transactions-create.json
```

Expected JSON shape:

```json
{
  "transactions": [
    {
      "amount": 42.5,
      "transactionDate": "2026-05-05T14:30:00-04:00",
      "description": "Groceries",
      "notes": "Costco",
      "categoryCode": "groceries",
      "householdId": 1,
      "author": { "telegramId": "123456789" }
    }
  ]
}
```

Get transactions by ID:

```bash
$VOLTR transactions get --ids 101,102,103
$VOLTR transactions get --ids 101 --format compact
$VOLTR transactions get --ids 101 --include-deleted
```

List matching transactions as JSON:

```bash
$VOLTR transactions list \
  --from-date 2026-05-01T00:00:00-04:00 \
  --to-date 2026-05-31T23:59:59-04:00 \
  --search "Groceries" \
  --sort transaction_date \
  --order desc \
  --limit 100 \
  --offset 0
```

List matching transactions as CSV:

```bash
$VOLTR transactions list \
  --format csv \
  --household-id 1
```

Useful list filters:

- `--author-id INT-64`
- `--household-id INT-64`
- `--from-date RFC3339`
- `--to-date RFC3339`
- `--search STRING`
- `--include-deleted`
- `--only-deleted`

Sort fields are `transaction_date`, `created_at`, `amount`, and `id`. Sort order is `asc` or `desc`.

Update one transaction:

```bash
$VOLTR transactions update \
  --id 101 \
  --amount 45.00 \
  --description "Updated groceries" \
  --category groceries
```

Clear nullable fields:

```bash
$VOLTR transactions update \
  --id 101 \
  --clear-description \
  --clear-notes \
  --clear-category \
  --clear-household-id
```

Update transactions in bulk from a file, or omit `--input` to read from stdin:

```bash
$VOLTR transactions update-bulk --input /tmp/transactions-update.json
```

Expected JSON shape:

```json
{
  "transactions": [
    {
      "id": 101,
      "amount": 45.0,
      "categoryCode": "groceries"
    }
  ]
}
```

Soft-delete transactions:

```bash
$VOLTR transactions delete \
  --ids 123,124 \
  --reason "duplicate import" \
  --deleted-by-user-id 1
```

Restore soft-deleted transactions:

```bash
$VOLTR transactions restore \
  --ids 123,124 \
  --restored-by-user-id 1
```

## Users

Create a user:

```bash
$VOLTR users create \
  --name "Rafael" \
  --telegram-id "123456789"
```

Supported external identity flags are `--discord-id`, `--telegram-id`, `--phone-number`, and `--whatsapp-id`.

Update a user:

```bash
$VOLTR users update \
  --id 4 \
  --name "Rafael M" \
  --discord-id "987654321"
```

Clear external identities:

```bash
$VOLTR users update \
  --id 4 \
  --clear-discord-id \
  --clear-telegram-id \
  --clear-phone-number \
  --clear-whatsapp-id
```

Get or list users:

```bash
$VOLTR users get --id 4
$VOLTR users list
```

Resolve a user by exactly one identity selector:

```bash
$VOLTR users resolve --telegram-id "123456789"
$VOLTR users resolve --author-id 4
```

Other supported resolve selectors are `--discord-id`, `--phone-number`, and `--whatsapp-id`.

## Households

Look up a household by exactly one selector:

```bash
$VOLTR households get --name "Home"
$VOLTR households get --id 1
$VOLTR households get --guild-id "1234567890"
```

List households and household users:

```bash
$VOLTR households list
$VOLTR households users --household-id 1
```

A household `id` can be passed to transaction commands as `--household-id` and to household budget commands as `--household-id`.

## Categories

Create a category. If `--code` is omitted, the app generates a lowercase slug from the name.

```bash
$VOLTR categories create "Groceries" \
  --code groceries \
  --description "Food and household supplies"
```

List active categories, or include inactive ones:

```bash
$VOLTR categories list
$VOLTR categories list --include-inactive
```

Rename a category by code:

```bash
$VOLTR categories rename groceries "Groceries and Supplies"
```

Deactivate a category by code:

```bash
$VOLTR categories deactivate groceries
```

Category codes can be passed to transaction commands as `--category` and to budget line commands as comma-separated `--categories` values.

## Budgets

Budgets are monthly and owned by exactly one household or user. `--month` uses `YYYY-MM`.

Get an existing household monthly budget:

```bash
$VOLTR budgets get \
  --household-id 1 \
  --month 2026-05
```

Ensure a household monthly budget exists. `--create` calls the idempotent ensure endpoint directly; without it, the CLI performs a read-only GET and a missing budget remains missing. A newly ensured month copies the latest prior budget structure for the same owner, or starts empty when no prior budget exists.

```bash
$VOLTR budgets get \
  --household-id 1 \
  --month 2026-05 \
  --create
```

Get or create a personal monthly budget:

```bash
$VOLTR budgets get \
  --user-id 4 \
  --month 2026-05 \
  --create
```

Add a budget line. Amounts are decimal strings with at most two decimal places. Category inputs use comma-separated category codes. A category can appear on only one line within the same budget.

```bash
$VOLTR budgets lines add \
  --budget-id 12 \
  --name "Groceries" \
  --amount 800.00 \
  --categories groceries,costco \
  --sort-order 10
```

Update a budget line by line ID:

```bash
$VOLTR budgets lines update 44 \
  --name "Food" \
  --amount 900.00 \
  --categories groceries,restaurants \
  --sort-order 20
```

Passing `--categories` on update replaces the line's category mappings. Passing `--categories ""` clears them.

Delete a budget line by line ID:

```bash
$VOLTR budgets lines delete 44
```

`lines add`, `update` and `delete` accept `--reason` and `--by` for the budget
history. `--by` defaults to `cli`; API clients that send none are recorded as
`api`.

Move money from one line to another in the same budget. The total does not
change. Lines are given by ID or by name:

```bash
$VOLTR budgets move --budget 12 --from Fun --to Groceries --amount 40.00 \
  --reason "dinner with friends" --by voltio
```

The result shows both lines before and after, with what is `remaining` on each.
A line cannot drop below what is already spent on it; the error says how much
can move.

Show a budget's history, newest first:

```bash
$VOLTR budgets changes --budget 12
$VOLTR budgets changes --budget 12 --format text
```

Show budget actuals:

```bash
$VOLTR budgets report 12
```

The report returns budget metadata, report lines, and totals. Line actuals are derived from categorized transactions in the budget period. Transactions without categories are reported separately in `totals.uncategorizedActualAmount`.

## Dates and times

A `transactionDate` of exactly midnight UTC (`2026-05-05T00:00:00Z`) is taken to
be a date without a time and is stored as noon America/Toronto of that date, so
responses show `12:00` with the Toronto offset. Any other value is stored as
given. The same applies to `--at` and `--as-of` below: midnight UTC means that
day. Cash days (`YYYY-MM-DD`) and month edges are America/Toronto.

## Cash commands

Money is written like `1234.56`, without `$` or commas. Accounts, pay sources and
costs are selected by name, ignoring case. Output is JSON.

The user is `--user-id`, else `VOLTR_USER_ID`, else `defaults.userId`. Households
are `--household-id` (repeatable), else `VOLTR_HOUSEHOLD_ID` (comma-separated),
else `defaults.householdIds`. Without one, no household budget is counted.

### cash

```bash
$VOLTR cash position --format text
$VOLTR cash reviewed --through 2026-05-09
$VOLTR cash settings
$VOLTR cash settings set --cushion 500.00 --horizon-days 14 --max-age-days 3
```

`cash position` returns JSON without the projected days (only
`projection.lowest`); add `--projection` for all of them. `status` is `ok` or
`needs_update`. With `needs_update`,
`wiggleRoom`, `freeToSpend`, `budgetLeft` and `totals` are `null`, there is no
`projection`, `reasons` says what is missing (each with a `fix` list of
commands to run), and
the exit status is still `0`. `--format text` prints short lines for a chat: the
results, warnings and then how each was reached without zero rows, or for each
reason what to run.

A warning leaves the figures in place. Those that a command can settle carry a
`fix` too, and the text prints it under the warning:

- `set_aside_unsure`: the set-aside used a pay's expected amount; `pay receive`
  it with what landed.
- `card_closed_since_balance`: a closed card is still subtracted, and purchases
  on it after its last balance may not be logged, so the figure may be too high;
  record the chequing balance again.
- `paid_from_closed_account`: a cost was paid from a closed account after the
  last chequing balance, so it is still subtracted; record chequing again.
- `assumed_payment`: a logged purchase was taken to be a cost's payment. If it
  is, `costs link` confirms it; if it is not, the figure may be too high.

```text
wiggleRoom  = chequing + pay still coming this month - cards - logged since the
              balances - paid but not in a balance - unspent budget - set aside
freeToSpend = wiggleRoom - planned costs through the horizon - cushion
```

Pay after month end is shown and counted in neither. `cash reviewed --through`
says that every transaction up to and including that day is entered.

### accounts and balances

```bash
$VOLTR accounts add chequing --kind chequing   # chequing, card, savings, investment
$VOLTR accounts add visa --kind card
$VOLTR accounts rename visa "TD Visa"
$VOLTR accounts close "TD Visa" --on 2026-05-31
$VOLTR accounts list
$VOLTR balances set chequing=1200.50 "TD Visa=300" --as-of 2026-05-09T18:00:00-04:00
$VOLTR balances history chequing
```

Accounts are ordered chequing, cards, savings, investments, then by name, and
`accounts list` shows each one's latest `balance` with its `ageDays` (`null` if
none was ever recorded). `accounts close` is refused while a cost still to be
paid names the account: give it another with `costs edit NAME --from-account`.

`balances set` records all the balances or none. On cards a positive amount is
owed. Without `--as-of` the balances are read as of now.

### pay

```bash
$VOLTR pay sources add "Day job" --frequency biweekly --anchor 2026-05-01 --amount 2000.00
$VOLTR pay sources edit "Day job" --amount 2100.00
$VOLTR pay sources end "Day job" --last 2026-12-31
$VOLTR pay list --from 2026-05-01 --to 2026-06-30
$VOLTR pay load --input calendar.csv
$VOLTR pay receive 2026-05-15 --amount 2004.10 --on 2026-05-15
$VOLTR pay undo 2026-05-15
$VOLTR pay waiting 2026-05-29                     # due, and not landed yet
$VOLTR pay rules add --pay-of-month 3 --whole
$VOLTR pay rules add --amount 200.00 --from 2026-05-01
$VOLTR pay rules end 7 --last 2026-12-31
$VOLTR pay set-aside 2026-05-15 --amount 700.00   # or --none, --use-rule
$VOLTR pay moved 2026-05-15 --on 2026-05-16       # or --undo
```

When a pay is due, answer with one of two commands: `pay receive` if it landed,
`pay waiting` if it has not. A waiting mark says "as of now": it holds for the
rest of that day, and only against a chequing balance recorded before it, so the
position asks again the next day or after a new balance. The pay is meanwhile
counted as still coming, except on the last day of the month, when it may only
land next month and is left out. Receiving the pay clears the mark.

`pay list` gives each pay a `state`, the same one the position uses: `coming`,
`in_balance`, `assumed_in_balance` or `unconfirmed`.

`--source NAME` is needed only when there is more than one pay source. `pay load`
reads a file or stdin, either `date,amount` lines (amount optional) or
`{"pays":[{"date":"2026-05-15","amount":"2000.00"}]}`. It replaces expected,
untouched pays between the first and last date; received pays stay.

`--on` gives the day something happened and `--at` the exact time; give at most
one, and neither means now. A day on its own is ambiguous against a balance read
the same day, and the position then warns, so prefer `--at` when it is known.
For the position, a time of exactly midnight or noon Toronto, on a transaction
or a mark, means the day alone.

### costs

```bash
$VOLTR costs add Rent --amount 1500.00 --due 2026-05-31 --every-months 1 \
  --category rent --household-id 1 --next-month-budget
$VOLTR costs add "Festival pass" --amount 400.00 --due 2026-09-01
$VOLTR costs edit Rent --amount 1550.00 --from-account chequing
$VOLTR costs end Rent --last 2027-04-30
$VOLTR costs list
$VOLTR costs upcoming --to 2026-07-31
$VOLTR costs pay Rent 2026-05-31 --on 2026-05-30 --transaction-id 101
$VOLTR costs link Rent 2026-05-31 --transaction-id 101
$VOLTR costs skip Rent 2026-06-30
$VOLTR costs change Rent 2026-07-31 --to 2026-08-02 --amount 1600.00   # or --reset
$VOLTR costs undo Rent 2026-05-31
```

The date argument is always the due date the cost's rule gives (`dueOn`), even
after it was moved. With `--category`, say whose budget has the line:
`--household-id` or `--personal`. `--next-month-budget` is for a cost that
belongs to the following month's budget. A cost paid from a savings or
investment account is listed with `fromSavings` and never changes free to spend.

## Nanobot Mapping

Map Nanobot sender metadata to exactly one CLI identity flag.

Discord:

```bash
$VOLTR transactions create \
  --amount 12.99 \
  --transaction-date 2026-05-05T14:30:00-04:00 \
  --description "Discord purchase" \
  --author-discord-id "$sender_id" \
  --household-id 1
```

Telegram:

```bash
$VOLTR users resolve \
  --telegram-id "${metadata_user_id:-$sender_id}"
```

When Nanobot falls back to sender IDs like `123456789|rafael`, the application normalizes Telegram identity matching to the stable numeric ID.

WhatsApp phone number:

```bash
$VOLTR transactions create \
  --amount 18.00 \
  --transaction-date 2026-05-05T14:30:00-04:00 \
  --description "WhatsApp phone sender" \
  --author-phone-number "$sender_id" \
  --household-id 1
```

WhatsApp LID/JID:

```bash
$VOLTR transactions create \
  --amount 18.00 \
  --transaction-date 2026-05-05T14:30:00-04:00 \
  --description "WhatsApp JID sender" \
  --author-whatsapp-id "$sender_id" \
  --household-id 1
```

## Goals and forecast

These commands take `--user-id` and `--household-id` like `cash position`, with
the same environment variables and config defaults. Money is a decimal string,
months are `YYYY-MM`. Goals, scenarios, budget lines and costs go by name.

Goals marked private show `private: true`. **Private goals must not go into
shared messages:** add `--hide-private` to anything others will see. It leaves
out their names and amounts. Totals still include their money, so totals can
hint at a private goal: a month where little else moves can show its amount.

Differences never count "never" as a month. `fundedSooner` and `spentSooner` are
null unless the goal gets there in both forecasts; `planFundedMonth` and
`planSpentMonth` give the month compared against (null: not within the
forecast's months), and `fundedMonth` and `spentMonth` the new one.

### goals

```bash
$VOLTR goals list
$VOLTR goals show Trip
$VOLTR goals add Trip --kind buy --target 6000 --account travel --spend 2027-10
$VOLTR goals add "Buffer" --kind keep --target 10000 --account buffer
$VOLTR goals edit Trip --target 6500
$VOLTR goals reorder "Buffer" Trip
$VOLTR goals pause Trip      # also resume, finish, delete
$VOLTR goals earmark Trip --amount 200   # --amount=-200 takes it back
```

`list` gives the order, the money saved so far (from recorded balances; `null`
if unknown), target, percent, and the month each goal is funded and bought in
the current plan. `--kind buy` is spent when funded unless `--spend YYYY-MM`
says when.
`--pays-shortfall=false` (default true) stops chequing paying what a goal lacks
when it is bought. A target in pieces is `--part price=5000 --part tax=650`. `--target`
on `edit` replaces the pieces with one figure. Earmarks split an account that
several goals share. When a second goal joins an account, the balance is
earmarked to the first one and listed among the changes. Saved is `null` when a
shared account's split is unknown.
A goal with earmarks or in a saved baseline cannot be deleted; finish it.
A cost that follows a goal is removed with `plan apply`:
`{"goals":[{"name":"Trip","followCosts":[{"name":"Insurance","remove":true}]}]}`.

### forecast

```bash
$VOLTR forecast --format text
$VOLTR forecast --change "salary.raise percent=10 from=2027-03" --format text
$VOLTR forecast --scenario "Raise" --change "goal.target key=Bike amount=30000"
$VOLTR forecast changes
$VOLTR forecast compare "Raise" "Dearer rent" --format text
$VOLTR forecast sensitivity --format text
```

The answer lists each goal's funded and bought month and shortfall, free money
per month (first year average), `freeAfterPurchases` (once every goal with a
running cost is bought; `null` if there is none), `tightestAfterPurchases` (the
lowest of those months with only the usual number of pays and no refund; it can
be negative, so quote it with the average), the lowest chequing balance and its month, and
warnings. With `--scenario` or `--change` it also has the `difference` from the
current plan; in text, no difference reads `same`. `assumptions` lists the figures it rests on that are only assumed
or rough: say so when repeating the answer.

`status` is `needs_update` when the forecast starts from old or missing
balances: the answer is still given, but **say it is rough**, with the `reasons`.
`cautions` say the opening balance may be high or low. `cash position` lists the
commands that fix the reasons.

With `--hide-private`, figures that would give away a private goal's running or
following costs read `left out: includes a private goal`.

`--change` is an operation followed by `field=value`, and can be repeated.
`forecast changes` lists every operation with an example. Names may hold spaces.
`--input changes.json` (or `-`) takes the same changes as JSON. Other flags:
`--months` (36), `--from YYYY-MM`, `--monthly` for a row per month, and
`--corrections all|none` for one run without changing what is stored.

### scenarios

```bash
$VOLTR scenarios save "Raise" --change "salary.raise percent=10 from=2027-03"
$VOLTR scenarios list
$VOLTR scenarios show Raise
$VOLTR scenarios rename Raise "Big raise"
$VOLTR scenarios delete "Big raise"
```

A scenario that no longer fits the plan is listed with the reason in `broken`.

### plan

```bash
$VOLTR plan export > plan.json       # includes private goals: never share it
$VOLTR plan show --hide-private
$VOLTR plan apply --input plan.json --dry-run
$VOLTR plan apply --input plan.json
$VOLTR plan facts
$VOLTR plan corrections all          # or none
$VOLTR plan baseline save --name start
$VOLTR plan baseline list
$VOLTR plan actuals --baseline 1 --through 2027-03
```

`apply` takes a document in the shape `export` writes, changes only what the
document gives, and lists what changed; applying an export changes nothing. It
is how to set what has no command, such as a payroll:

```json
{"incomeSources": [{"name": "Day job",
  "payroll": {"salary": [{"effectiveOn": "2026-01-01", "annual": "70000.00"}]}}],
 "facts": {"assumptions": [{"name": "flexible_monthly", "value": 600,
  "confidence": "rough"}]}}
```

`actuals` compares a saved baseline with the records. A figure that cannot be
known has `actual: null` and `missing` says why.
