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
`transfers`, `pay`, `recurring` and `costs`).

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

`--account` names the author's account that paid, or that was paid into. It is
required for days after the author's chequing account or a card was opened in
Voltr, and refused for days before that account's opening balance. In bulk JSON
the field is `account`. `transactions list --account visa` filters by it, and it
is the `account` column of the CSV.

`--budget-month YYYY-MM` counts a transaction in another month's budget than that
of its date, such as groceries bought on December 26 for January. The date stays
the real one, so balances and card payments stay right, and the month's budget
need not exist yet. Without it, a payment of a bill or planned cost counts in the
month that is budgeted in, and anything else in the month of its date. It can be
up to a year from the date. In bulk JSON the field is `budgetMonth`, and it is the
last column of the CSV. To split one receipt over two months, log two transactions.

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
  --clear-household-id \
  --clear-account \
  --clear-budget-month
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
$VOLTR budgets report 12 --format text
```

Budget lines are manual variable spending caps; recurring bills are tracked separately and never alter budget line allocations. The report returns budget metadata, manual report lines (each with any recurring bills in the same category attached under `bills` without affecting the line's own actuals), standalone recurring bill categories (`billCategories`, for bills whose category has no manual line), unmapped manual transactions, and totals (`allocationAmount`/`actualAmount`/`remainingAmount` for manual lines, `billsExpectedAmount`/`billsActualAmount`/`billsRemainingAmount` for recurring bills, and `combinedAllocationAmount`/`combinedActualAmount`/`combinedRemainingAmount` for the full month).

Transactions matched or linked to a recurring bill count against that bill in the bill's budget month (respecting `budgetMonthOffset`) and are excluded from manual budget line actuals and unmapped spending. Non-recurring transactions count in their own `budgetMonth` if given, in that of a one-off cost they paid, or else in the month of their date. The actuals of `budgets move` follow the same rule. Transactions without categories are reported separately in `totals.uncategorizedActualAmount`.

## Dates and times

A `transactionDate` of exactly midnight UTC (`2026-05-05T00:00:00Z`) is taken to
be a date without a time and is stored as noon America/Toronto of that date, so
responses show `12:00` with the Toronto offset. Any other value is stored as
given. The same applies to `--at` and `--as-of` below: midnight UTC means that
day. Cash days (`YYYY-MM-DD`) and month edges are America/Toronto.

## Cash commands

Money is written like `1234.56`, without `$` or commas. Accounts, pay sources,
payments and costs can be selected by friendly name (ignoring case, including
`Parent/Pocket` for pockets) or by numeric ID. Output is JSON.

The user is `--user-id`, else `VOLTR_USER_ID`, else `defaults.userId`. Households
are `--household-id` (repeatable), else `VOLTR_HOUSEHOLD_ID` (comma-separated),
else `defaults.householdIds`. Without one, no household budget is counted.

### cash

```bash
$VOLTR cash position --format text
$VOLTR cash reviewed --through 2026-05-09
$VOLTR cash settings
$VOLTR cash settings set --cushion-amount 500.00 --upcoming-costs-days 14
$VOLTR cash settings set --transactions-stale-after-days 3 --bank-check-every-days 14
$VOLTR cash settings set --auto-save-min-interval-months 3 --auto-save-min-amount 100
```

`cash position` returns JSON without the projected days (only
`projection.lowest` and `projection.cardPayments`); add `--projection` for all of
them. `status` is `ok` or `needs_update`. With `needs_update`, `unbudgetedCash`,
`freeToSpend`, `limit`, `budgetLeft` and `totals` are `null`, there is no
`projection`, `reasons` says what is missing (each with a `fix` list of commands
to run), and the exit status is still `0`. `--format text` prints short lines for
a chat: the results, warnings and then how each was reached without zero rows, or
for each reason what to run.

```text
unbudgetedCash = chequing + pay still coming this month - owed on cards
                 - spending that names no account - left in each budget line
thisMonth      = unbudgetedCash - planned costs through the horizon
                 - saved for bills and costs - cushion
lowestPoint    = lowest projected chequing over 42 days, from the next card
                 payment on - saved for bills and costs - cushion
freeToSpend    = the smaller of thisMonth and lowestPoint
```

The horizon is the end of the month, or `upcoming-costs-days` from today if that's
later. An overspent line counts as zero. Pay after month end is shown and is only in the
projection. `limit` has both figures, which one won (`by`) and its `date`.

`chequingBreakdown` lists where the money in chequing is going: each card, bills
and costs, budgets, each thing saved for, the cushion, what is kept for the lowest
point, and free to spend. It adds up to the chequing balance; pay still to come
this month is a negative line. `suggestedTransfers` has the transfers that put
money for a cost in the account that pays it, or bring it back when chequing or a
card paid instead, each with the command that logs it in `run`.

`cash reviewed --through` says that every transaction up to and including that
day is entered; the position asks again after `transactions-stale-after-days`.

These block the results: `no_chequing_account`, `missing_balance`, `check_due`
(no bank check in `bank-check-every-days` on chequing or a card), `confirm_pay`,
`confirm_payment`, `missing_budget` and `transactions_incomplete`.

A warning leaves the figures in place. Those that a command can settle carry a
`fix` too, and the text prints it under the warning:

- `balance_difference`: the bank showed something else than what is logged at the
  last check. The figures use what is logged.
- `transactions_without_account`: spending since the accounts were opened that
  names none. It is subtracted.
- `card_payment_not_logged`: a card's payment day passed without a transfer to
  it. All it owes is taken to leave chequing today.
- `low_before_card_payment`: chequing drops below the cushion before the next
  card payment. Free to spend does not include this.
- `price_changed`, `charged_after_end`: a bill charged another amount, or after
  its end date.
- `may_be_paid`: a transaction looks like a payment. `recurring link` or `costs
  link` settles it, or `unlink` if it is something else. Until then the payment is
  still held.
- `partly_paid`: some of a payment is in and the rest is still held. Link the
  rest, or `link --close` if nothing more is coming.
- `pockets_short`: an account has less than its pockets should hold, after
  overspending for example. Free to spend is below zero by that much. The next
  money in puts it back; `fix` has the commands that take it out of a pocket for
  good instead.
- `pocket_gave_too_much`: a pocket gave money up for overspending that was
  corrected since. `fix` moves it back.
- `overdue_cost`, `pay_waiting`, `pay_may_have_landed`, `taken_as_in_opening`,
  `same_day_as_opening`, `savings_check_due`: the message says what is uncertain.

### accounts

```bash
$VOLTR accounts add Chequing --kind chequing --balance 1200.50
$VOLTR accounts add Visa --kind card --balance 300 --payment-day 28   # default: last day
$VOLTR accounts add Buffer --kind savings --balance 5000
$VOLTR accounts add Fund --kind investment --balance 9000
$VOLTR accounts add "Trip pocket" --pocket-of Buffer
$VOLTR accounts edit Visa --name "TD Visa" --payment-day 31
$VOLTR accounts list
$VOLTR accounts check Chequing=1180.25 "TD Visa=310"    # what the bank shows now
$VOLTR accounts accept Chequing --reason "bank fee"     # or --undo
$VOLTR accounts history Chequing
$VOLTR accounts close "TD Visa" --on 2026-05-31
```

An account starts from one opening balance, and everything logged on it since
moves it. No balance is stored: `accounts list` adds it up. Nothing can be dated
before the opening. An investment has no such sum: its balance is the last value
typed in, and only transfers go in or out.

`accounts check` records what the bank shows, for all the accounts given or none.
It changes no balance. Each result has the `difference`, the bank less what is
logged; on cards a positive amount is owed. Logging what was missing clears the
difference by itself. `accounts accept` counts it without an explanation, from
that check on. The first reading of an account without an opening balance becomes
the opening. A check cannot be dated before the last one. Without `--as-of` it is
taken as of now.

`accounts list` has each account's `lastCheck`, `checkDueOn` and
`transactionsSinceCheck`. `accounts close` is refused while the account owes
money or is overdrawn, while a payment still to come names it, or while it has
open pockets. A closed account cannot be given to a cost to be paid from.

A pocket is a part of chequing or of a savings account kept for something. Costs
that are saved for get one by themselves, see Saving ahead, and `--pocket-of` adds
one by hand. It starts empty, and money goes in and out with `transfers`. The bank
does not know pockets: `accounts check` compares the whole account, pockets
included, and refuses a pocket. `balance` of the account includes them, and
`notAssigned` is the rest. Nothing has to name a pocket: what names the account
uses the money outside them. A pocket added by hand has to be empty before it can
be closed, and an account cannot close with pockets like that open.

A pocket's name has to be free in its own account only, so chequing and savings
may both have a Trip. Then say which: `Chequing/Trip` or `Buffer/Trip`. Account
names have no slash.

When an account has less than its pockets should hold, they cover for it: first
those without a due date, then the ones due last. `balance` is what is there now
and `short` what has to come back. None of this is logged, so correcting the
spending undoes it.

### transfers

```bash
$VOLTR transfers add 300 --from Chequing --to "TD Visa" --on 2026-05-31
$VOLTR transfers add 70 --from "Home insurance" --to Chequing --preview --format text
$VOLTR transfers list --account "TD Visa"
$VOLTR transfers delete 12
```

With a pocket on either side, the result's `pocket` has what is in it, what goes
in next month, free to spend and what next month has left after its pay, budgets,
costs and saving, `before` and `after`. A negative figure there means next month
cannot take it. `--preview` shows this and logs nothing.

One bank transfer for several pockets is logged as it happened, and then divided:
500 from Chequing to Buffer, then 200 and 300 from Buffer to its pockets.

Money between the user's own accounts. Paying a card is a transfer, never a
transaction, so it is not counted as spending twice.

### pay

```bash
$VOLTR pay sources add "Day job" --frequency biweekly --anchor 2026-05-01 --salary 60000
$VOLTR pay sources add "Side job" --frequency monthly --anchor 2026-05-15 --net 400.00
$VOLTR pay sources end "Side job" --last 2026-12-31
$VOLTR pay salary set 63000 --from 2027-01-01 --note raise
$VOLTR pay salary list
$VOLTR pay payroll show
$VOLTR pay payroll set --retirement-percent 5 --retirement-from 2026-06 --tax-at-source
$VOLTR pay payroll match 3=1 5=0.5                 # in full to 3% of gross, half to 5%
$VOLTR pay payroll deduction set Insurance 20.00
$VOLTR pay list --from 2026-05-01 --to 2026-06-30
$VOLTR pay load --input calendar.csv
$VOLTR pay receive 2026-05-15 --amount 1804.10 --on 2026-05-15
$VOLTR pay undo 2026-05-15
$VOLTR pay waiting 2026-05-29                      # due, and not landed yet
```

A job has a yearly salary or a fixed take-home. With a salary, the take-home of
each pay is worked out: gross, less income tax, CPP and EI by the rules for
Ontario, less retirement savings and fixed deductions. CPP and EI stop once the
year's maximum is reached, so later pays are larger. A raise is another salary
from a day on. `--withholding-scale` adjusts the income tax when real payslips
differ. The employer's match is shown and never counted as take-home. After 2027
the rules of 2027 are used until newer ones are added.

When a pay is due, answer with one of two commands: `pay receive` if it landed,
`pay waiting` if it has not. A waiting mark says "as of now": it holds for the
rest of that day, so the position asks again the next day. The pay is meanwhile
counted as still coming, except on the last day of the month, when it may only
land next month and is left out. Receiving the pay clears the mark.

`pay list` gives each pay a `state`, the same one the position uses: `coming`,
`in_balance`, `assumed_in_balance` or `unconfirmed`.

`--source NAME` is needed only when there is more than one pay source. `pay load`
reads a file or stdin, either `date,amount` lines (amount optional) or
`{"pays":[{"date":"2026-05-15","amount":"2000.00"}]}`. It replaces expected,
untouched pays between the first and last date; received pays stay.

`pay receive` adds what landed to chequing and keeps the gross of that pay, the
one the salary gives unless `--gross` says another.

`--on` gives the day something happened and `--at` the exact time; give at most
one, and neither means today. A day on its own is ambiguous on the day an account
was opened, and the position then warns, so prefer `--at` when it is known.
For the position, a time of exactly midnight or noon Toronto, on a transaction
or a mark, means the day alone.

### recurring

```bash
$VOLTR recurring suggest
$VOLTR recurring add Music --subscription --amount 12.00 --due 2026-05-08 \
  --category subscriptions --personal --from-account "TD Visa" \
  --statement-pattern 'music ?co'
$VOLTR recurring add Rent --amount 1500.00 --due 2026-05-31 \
  --category rent --household-id 1 --next-month-budget
$VOLTR recurring add "Home insurance" --amount 360.00 --due 2026-11-14 --every year \
  --category insurance --household-id 1
$VOLTR recurring list --format text
$VOLTR recurring price Music 13.00 --from 2026-07-08
$VOLTR recurring edit Music --statement-pattern 'music ?co|mscinc'      # '' removes it
$VOLTR recurring end Music --last 2026-08-08
$VOLTR recurring link Rent 2026-05-31 --transaction-id 101 --transaction-id 102
$VOLTR recurring link Rent 2026-05-31 --close
$VOLTR recurring unlink Rent 2026-05-31 --transaction-id 102
$VOLTR recurring skip Rent 2026-06-30
$VOLTR recurring change Rent 2026-07-31 --to 2026-08-02 --amount 1600.00   # or --reset
$VOLTR recurring undo Rent 2026-05-31
```

Bills and subscriptions: anything that repeats. `--every` is `week`, `month`
(default), `year` or a number of them, like `2weeks` or `3months`. `--due` is the
next due date or the latest one, up to 31 days ago. `--rough` is for an amount
that changes each time.

`recurring list` has the user's own payments with their `state`, `nextDueOn`, and
what they cost per month and year:

- `paid`: its transactions add up to the amount, or one is there for a `--rough`
  amount, or it was closed.
- `partly_paid`: past due, with only a part paid.
- `due_soon`: due in the next 7 days. `upcoming`: later than that.
- `late`: more than 3 days past due, no match, and transactions are entered
  through then.
- `unknown`: past due, and transactions are not entered that far.
- `ended`: past its end date.

Only transactions pay a bill. One that carries its name as whole words, or matches
`--statement-pattern`, a regular expression that ignores case, within 20% of the amount and 5 days of the date, is recognised.
Smaller ones with the name and the bill's category count as parts. Anything else
is linked by hand: `recurring link` takes any number of transactions, from the
user or anyone in the household, and each transaction pays one bill. `--close`
says nothing more is coming, `--more` that a rough amount is not all in yet. When
someone else paid it and there is no transaction, `recurring skip` it. A payment
counts in the budget month of its bill, whatever day the money left.

`recurring unlink` says a transaction did not pay a bill, whether it was linked by
hand or recognised by name. It is not recognised as that bill again, unless it is
linked. `recurring undo` only forgets what was said by hand, so a transaction that
carries the name is recognised again.

Recurring bills are decoupled from manual budget lines: adding, editing,
repricing, skipping, or ending a recurring bill never modifies `budget_line`
allocations. With `--category` (and `--household-id` or `--personal`), the bill
is displayed transparently under that category in the monthly budget report and
web dashboard (attached beneath a matching manual budget line without affecting
its manual cap, or grouped under its category when no manual line exists). In
`cash position`, unpaid recurring bills are counted directly in `plannedCosts`.
`recurring price` keeps the old price for earlier due dates and cannot start
before this month. A charge at another price is only pointed out.

A payment due every `auto-save-min-interval-months` months or less often, of
`auto-save-min-amount` or more, is saved for a part each month. See Saving ahead.

`recurring suggest` looks for charges with the same name, steady gaps and about
the same amount, and gives the command that adds each in `add`. It adds nothing.
A charge every four weeks is told apart from a monthly one: added as `4weeks`,
both occurrences appear in a month that has two.

### costs

```bash
$VOLTR costs add "Festival pass" --amount 400.00 --due 2026-09-01
$VOLTR costs edit "Festival pass" --amount 420.00 --from-account chequing
$VOLTR costs end "Festival pass" --last 2026-08-31
$VOLTR costs list
$VOLTR costs upcoming --to 2026-09-30
$VOLTR costs upcoming --cost "Festival pass" --to 2026-09-30
$VOLTR costs link "Festival pass" 2026-09-01 --transaction-id 101
$VOLTR costs change "Festival pass" 2026-09-01 --to 2026-09-05   # or --reset
$VOLTR costs add Trip --amount 3000.00 --due 2026-11-20 --pocket Buffer/Trip
$VOLTR costs add Laptop --amount 1200.00 --due 2026-12-01 --save-from 2026-08
```

One-off costs. `link`, `unlink`, `skip` and `undo` work as they do for `recurring`. A cost
is never paid by its name alone: when a transaction looks like it, the position
asks.

The date argument is always the due date the cost's rule gives (`dueOn`), even
after it was moved. With `--category`, say whose budget has the line:
`--household-id` or `--personal`. `--next-month-budget` is for a cost that
belongs to the following month's budget. `--rough` is for an amount that is only
about right.

### Saving ahead

A one-off cost, and a bill that comes rarely, is saved for in a pocket, a share a
month: from the month it was added, or the one the bill was last due in, until the
month before it is due. The share is what is still missing over the months left.
A one-off due in the month it is added needs no pocket.

By default that is for amounts of 100 or more, and for bills due every 3 months or
less often. `cash settings set` changes both. `--save-up` and `--no-save-up` decide
it for one cost or bill. `--save-from 2026-08` starts saving in that month instead,
so nothing is held before it, and saves for a small one too. What is not saved for
is counted once it is due within the horizon.

Each gets a pocket of its own in chequing, with the cost's name:

- `pay receive` puts this month's shares in, soonest due first, as far as the money
  outside the pockets goes. A later pay that month finishes it, and `pay undo`
  takes it out again. Until a share is in its pocket, chequing holds it back.
- Paying the cost from chequing or a card empties the pocket by that much. Nothing
  has to be moved.
- Taking money out after that settles the month, and the months left share what is
  missing. To save 50 instead of 120, move 70 out; to skip the month, all of it; to
  save more, move more in. In the last month before it is due, what is missing is
  held back whatever is taken out.
- Once the cost is paid and does not repeat, or has ended, what is left goes back
  to the account and the pocket closes, at the next change to a cost, a pay or an
  account.

`--pocket` names another pocket: one that several costs share, filled for the
earliest first, or one in a savings account. `edit --own-pocket` goes back. Voltr
cannot move money into savings, so there the share is held in chequing until a
transfer is logged, and `suggestedTransfers` says how much, never more than chequing
can spare before the next pay. What is moved in a month counts as its share. When
chequing or a card paid the cost, a transfer back is suggested, and the pocket stays
open until the money is back or about two months have passed.

A cost that savings pays (`--from-account`) needs no pocket: what the account holds
outside its pockets counts for it. What it pays by the horizon has to be there in
full, saved for or not.

`savedForBills` has what is `saved` for each, where (`account`), and what chequing
still holds back (`held`).

A bill that savings pays (`--from-account` or a pocket in savings) is paid from
savings rather than chequing, so it is not counted in `plannedCosts`; if savings
is short of what it owes soon, chequing holds only the shortfall.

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
