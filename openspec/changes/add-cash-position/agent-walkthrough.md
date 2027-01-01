# How an agent uses it

What to run for each kind of question. The agent's own skill isn't changed here. Amounts and names are invented. Add `--format text` for an answer that's ready to send, or leave it out for JSON.

## Set up once

```bash
voltr-finance accounts add chequing --kind chequing --balance 1200.50   # what the bank shows now
voltr-finance accounts add visa --kind card --balance 300.25 --payment-day 28
voltr-finance accounts add savings --kind savings --balance 5000.00
voltr-finance pay sources add "Day job" --frequency biweekly --anchor 2027-01-12 --salary 60000
voltr-finance pay payroll set --retirement-percent 5   # and what else the payslip holds back
voltr-finance pay load --input payroll-dates.csv        # the real dates, when payroll publishes them
voltr-finance recurring suggest                        # bills it finds, with the command that adds each
voltr-finance recurring add Rent --amount 1500.00 --due 2026-12-31 --category rent --household-id 1 \
  --next-month-budget --already-in-budget              # leaves on the 31st, belongs to next month
voltr-finance cash settings set --cushion-amount 500.00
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

- It landed just now: `voltr-finance pay receive 2027-01-26 --amount 2004.10`. It's added to chequing, and what the month still saves for costs goes into their pockets.
- It landed earlier: add the day, `--on 2027-01-26`.
- Not yet: `voltr-finance pay waiting 2027-01-26`. It holds until the end of the day.
- A raise: `voltr-finance pay salary set 63000 --from 2027-04-01`

A payday is a good moment to pass on `suggestedTransfers`. Once the owner has moved the money, log it with the command in `run`.

## Subscriptions and bills

```bash
voltr-finance recurring add Music --subscription --amount 12.00 --due 2027-01-08 \
  --category subscriptions --personal --from-account visa --statement-pattern 'music ?co' --already-in-budget
voltr-finance recurring add "Home insurance" --amount 360.00 --due 2027-11-14 --every year \
  --category insurance --household-id 1        # saved for in a pocket of its own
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

When a one-off cost is paid, log the transaction and link it: `voltr-finance costs link "Festival pass" 2027-09-01 --transaction-id 101`. Bills need this only when no logged transaction carries their name, for example rent sent in several transfers. A bill someone else paid is `recurring skip`. If Voltr took the wrong transaction for a bill, `recurring unlink` it with its id.

## Saving for something

```bash
voltr-finance costs add Trip --amount 3000.00 --due 2027-11-20     # gets a pocket in chequing
voltr-finance accounts add Laptop --pocket-of savings               # or one in savings
voltr-finance costs add Laptop --amount 1200.00 --due 2027-12-01 --pocket savings/Laptop
voltr-finance transfers add 150 --from Trip --to chequing --preview --format text
```

- Pockets in chequing fill by themselves when a pay is marked received. For one in savings, pass on `suggestedTransfers` and log the transfer once it's made.
- Leave pockets out of transactions. Name one only when its money is spent on something other than its own cost.
- Costs under 100 are only saved for with `--save-up`. `--save-from 2027-05` starts saving in May instead of now.
- "What is my chequing money for?": `chequingBreakdown` in `cash position`.
- "Can I skip saving this month?" or "only 50 this month": that's a transfer out of the pocket. Run it with `--preview`, show what next month would have left, and run it without after the owner agrees.
- `pockets_short` in the warnings: the owner spent money that was kept for something. Say which pocket is short and by how much. Doing nothing is fine, because the next money in puts it back. Run its `fix` only if the owner gives that money up.
- One bank transfer for two pockets: log it to the savings account, then one transfer from there to each pocket.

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
