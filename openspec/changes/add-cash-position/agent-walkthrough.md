# How an agent uses it

What to run for each kind of question. The agent's own skill isn't changed here. Amounts and names are invented. Add `--format text` for an answer that's ready to send, or leave it out for JSON.

## Set up once

```bash
voltr-finance accounts add chequing --kind chequing --balance 1200.50   # what the bank shows now
voltr-finance accounts add visa --kind card --balance 300.25 --payment-day 28
voltr-finance accounts add savings --kind savings --balance 5000.00
voltr-finance pay sources add "Day job" --frequency biweekly --anchor 2027-01-12 --amount 2000.00
voltr-finance pay load --input payroll-dates.csv        # the real dates, when payroll publishes them
voltr-finance recurring suggest                        # bills it finds, with the command that adds each
voltr-finance recurring add Rent --amount 1500.00 --due 2026-12-31 --category rent --household-id 1 \
  --next-month-budget --already-in-budget              # leaves on the 31st, belongs to next month
voltr-finance cash settings set --cushion 500.00
```

## "Can I afford a $90 dinner?"

1. `voltr-finance cash position`
2. `status` is `ok`: compare 90 with `freeToSpend`. If it doesn't fit, `budgetLines` shows where money is left.
3. `status` is `needs_update`: don't give a number. Ask for what `reasons` lists, run the command in each `fix`, then ask again.
4. Pass on any `warnings`. They say which way the figure may be off.

`freeToSpend` is the smaller of what this month leaves and the lowest projected chequing after the next card payment. `limit` says which one, with its date. It's the figure for "can I afford it?". `unbudgetedCash` is where things stand this month, before coming costs and the cushion. `budgetLeft` is only what's left in the budgets and says nothing about cash.

## New transactions

1. Log each one with its account: `voltr-finance transactions create ... --account visa`
2. Paying a card is a transfer: `voltr-finance transfers add 300.25 --from chequing --to visa --on 2027-01-28`
3. Say how far the records are complete: `voltr-finance cash reviewed --through 2027-01-14`

A date without a time is fine, except on the day an account was opened.

## Screenshots of the bank

Every 14 days, or whenever the owner sends balances: `voltr-finance accounts check chequing=1180.25 visa=310.00`

If a `difference` isn't zero, ask what's missing and log it. The difference clears by itself. If nobody knows, and after a yes: `voltr-finance accounts accept chequing --reason "unknown"`.

## Payday

- It landed just now: `voltr-finance pay receive 2027-01-26 --amount 2004.10`. It's added to chequing.
- It landed earlier: add the day, `--on 2027-01-26`.
- Not yet: `voltr-finance pay waiting 2027-01-26`. It holds until the end of the day.
- All of the month's third pay goes to savings: `voltr-finance pay rules add --pay-of-month 3 --whole`. For one pay only: `pay set-aside 2027-01-26 --amount 700.00`.
- The transfer to savings is done: `voltr-finance pay moved 2027-01-26 --to savings`

## Subscriptions and bills

```bash
voltr-finance recurring add Music --subscription --amount 12.00 --due 2027-01-08 \
  --category subscriptions --personal --from-account visa --statement-name "MUSIC CO" --already-in-budget
voltr-finance recurring add "Home insurance" --amount 360.00 --due 2027-11-14 --every year \
  --category insurance --household-id 1        # held back a part each month until November
voltr-finance recurring list --format text     # state, next date, cost per month and year
voltr-finance recurring price Music 13.00 --from 2027-03-08
voltr-finance recurring end Music --last 2027-04-08
```

- "What am I subscribed to?": `recurring list`, and look at `kind`.
- "Am I behind on anything?": the ones whose `state` is `late`. If any are `unknown`, ask for the missing transactions before answering.
- A new subscription shows up in the transactions: ask the owner, then add it. Its budget line follows, and `budgetChanges` says how.
- `price_changed` in the warnings: tell the owner, and run its `fix` after a yes.

## A month that isn't normal

```bash
voltr-finance costs add "Festival pass" --amount 400.00 --due 2027-09-01
voltr-finance costs upcoming --to 2027-09-30
voltr-finance cash position --projection     # JSON with chequing day by day for six weeks
```

When a one-off cost is paid: `voltr-finance costs pay "Festival pass" 2027-09-01 --transaction-id 101`. Giving the transaction avoids counting the money twice. Bills need this only when no logged transaction carries their name.

## Moving budget money

```bash
voltr-finance budgets move --budget 12 --from "Dining out" --to Groceries \
  --amount 40.00 --reason "guests this week" --by agent
voltr-finance budgets changes --budget 12 --format text
```

It refuses to go below what's spent and says how much can move. Which lines need the owner's yes first is up to the agent's instructions, because Voltr doesn't check that.

## Rules worth keeping in the agent's skill

- Never work out a cash figure when the status is `needs_update`.
- Every transaction names its account. A card payment is a transfer.
- Never accept a difference without the owner's yes.
