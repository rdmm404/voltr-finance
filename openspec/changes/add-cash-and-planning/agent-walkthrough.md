# How an agent uses it

What to run for each kind of question. Sections marked **not built** show the proposed commands. The agent's own skill isn't changed here. Amounts and names are invented. Add `--format text` for an answer that's ready to send, or leave it out for JSON.

## Set up once

```bash
voltr-finance accounts add chequing --kind chequing
voltr-finance accounts add visa --kind card
voltr-finance accounts add savings --kind savings
voltr-finance pay sources add "Day job" --frequency biweekly --anchor 2027-01-12 --amount 2000.00
voltr-finance pay load --input payroll-dates.csv        # the real dates, when payroll publishes them
voltr-finance costs add Rent --amount 1500.00 --due 2027-01-31 --every-months 1 \
  --category rent --household-id 1 --next-month-budget  # leaves on the 31st, belongs to next month
voltr-finance cash settings set --cushion 500.00
```

## "Can I afford a $90 dinner?"

1. `voltr-finance cash position`
2. `status` is `ok`: compare 90 with `freeToSpend`. If it doesn't fit, `budgetLines` shows where money is left.
3. `status` is `needs_update`: don't give a number. Ask for what `reasons` lists, run the command in each `fix`, then ask again.
4. Pass on any `warnings`. They say which way the figure may be off.

**Not built:** `freeToSpend` will be the smaller of the month sum and the lowest projected balance in the next six weeks. `limitedBy` will say which one, with the date of the lowest point.

`wiggleRoom` is where things stand this month. `freeToSpend` also keeps back coming costs and the cushion, so it's the one for "can I afford it?". `budgetLeft` is only what's left in the budgets and says nothing about cash.

## Screenshots of the bank and new transactions

The order matters. A date without a time is fine for a purchase already made. For one still to come today, give the time.

1. Log the missing transactions, as today.
2. Record all balances together: `voltr-finance balances set chequing=1200.50 visa=300.25`
3. Say how far the records are complete: `voltr-finance cash reviewed --through 2027-01-14`

**Not built:** recording balances will also return `check`, with what changed, what's explained and what isn't. If `unexplained` isn't zero, ask the owner what's missing.

## Payday

- It landed just now: `voltr-finance pay receive 2027-01-26 --amount 2004.10`, then record the balances again.
- It landed earlier: add the day, `--on 2027-01-26`. Without it, Voltr takes it as landing now and asks for a new balance.
- Not yet: `voltr-finance pay waiting 2027-01-26`. It holds until the end of the day.
- All of the month's third pay goes to savings: `voltr-finance pay rules add --pay-of-month 3 --whole`. For one pay only: `pay set-aside 2027-01-26 --amount 700.00`.
- The transfer to savings is done: `voltr-finance pay moved 2027-01-26`

## Subscriptions and bills (not built)

```bash
voltr-finance recurring suggest               # likely ones from past transactions
voltr-finance recurring add "Music" --kind subscription --amount 12.00 --due 2027-01-08 \
  --every 1month --category subscriptions --statement-name "MUSIC CO" --already-in-budget
voltr-finance recurring add "Home insurance" --kind bill --amount 360.00 --due 2027-11-14 \
  --every 1year --category insurance           # held back at 36.00 a month until November
voltr-finance recurring list --format text     # status, next date, cost per month and year
voltr-finance recurring edit Music --amount 13.00 --from 2027-03
voltr-finance recurring cancel Music --last 2027-04-08
```

- "What am I subscribed to?": `recurring list --kind subscription`.
- "Am I behind on anything?": `recurring list --status late`. If any are `unknown`, ask for the missing transactions before answering.
- A new subscription shows up in the transactions: ask the owner, then add it. Its budget line follows.
- A price changed: tell the owner, and edit it after a yes.

## A month that isn't normal

```bash
voltr-finance costs add "Festival pass" --amount 400.00 --due 2027-09-01
voltr-finance costs upcoming --to 2027-09-30
voltr-finance cash position --projection     # JSON with chequing day by day for six weeks
```

When a cost is paid: `voltr-finance costs pay Rent 2027-01-31 --transaction-id 101`. Giving the transaction avoids counting the money twice.

## Moving budget money

```bash
voltr-finance budgets move --budget 12 --from "Dining out" --to Groceries \
  --amount 40.00 --reason "guests this week" --by agent
voltr-finance budgets changes --budget 12 --format text
```

It refuses to go below what's spent and says how much can move. Which lines need the owner's yes first is up to the agent's instructions, because Voltr doesn't check that.

## "How's the trip coming along?"

`voltr-finance goals list` gives what's saved, the target, and when each goal is funded and bought. If `saved` is `null`, the amount isn't known: say that, don't estimate it.

## "What if I get a 10% raise in March?"

```bash
voltr-finance forecast --change "salary.raise percent=10 from=2027-03" --format text
voltr-finance forecast changes              # every kind of change, with an example
voltr-finance forecast sensitivity --format text   # what moves the goals most
```

Nothing is saved. To keep one: `voltr-finance scenarios save "Raise" --change "salary.raise percent=10 from=2027-03"`, then `forecast --scenario Raise` or `forecast compare Raise "New job"`.

Repeat what `assumptions` lists: the answer is only as good as those figures. If `status` is `needs_update`, say the forecast is rough and ask for the balances in `reasons`. Pass on `cautions` too.

## The plan itself changed

- One goal: `goals edit`, `goals reorder`, `goals finish`.
- Several things at once: `plan export`, edit the document, `plan apply --input plan.json --dry-run`, show the owner the list of changes, then apply it without `--dry-run`.
- Every few months: `plan baseline save --name spring`, and later `plan actuals` to see where reality differs.

## Rules worth keeping in the agent's skill

- Never work out a cash figure when the status is `needs_update`.
- Record balances for all accounts at the same time.
- Use `--hide-private` for anything someone else will read, and never share `plan export`.
- Say when a forecast rests on rough figures.
