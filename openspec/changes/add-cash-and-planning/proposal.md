## Why

Voltr records transactions and budgets, but can't answer "can I afford this?". It doesn't know what's in the bank, what's owed on cards, what pay is coming or which costs are due, so the owner works it out by hand. Long-term goals and forecasts live in a separate HTML page with its numbers typed into the code.

This adds both: the cash position now, and where the plan leads. The API and CLI come first, mainly for an AI agent that acts for the owner. The dashboard shows the same figures.

## Status

Most of this is built and tested on the `overhaul/finance` branch. Three parts are proposed and not built yet, and are marked **not built** below: the lowest-point limit on free to spend, the check for missing spending, and recurring payments.

## What Changes

### Cash position

- **Accounts and balances:** chequing, cards, savings and investments, with the time each balance was read and its history. Savings are shown and never counted as spendable.
- **Pay:** a repeating pattern per job, or the real payroll dates loaded ahead of time. Every pay is income. Setting part of it aside is a standing rule or a one-off choice, and nothing is set aside by default.
- **Planned costs:** one-off or repeating, inside or outside a budget, paid from chequing, a card or savings, with a tag for how sure the amount is. One paid from savings is listed and never lowers free to spend.
- **Two results:**

  ```text
  wiggle room   = chequing + pay still coming this month - cards
                  - spending logged since the balances - paid but not in a balance
                  - unspent budget (an overspent line counts as zero) - set aside
  free to spend = wiggle room - planned costs coming up - cushion
  ```

  Planned costs count through the end of the month, or 14 days ahead if that's later. Next month's pay is shown and never counted.
- **Lowest-point limit (not built):** the sum above looks at the end of the month, so it can call money free that is needed before the next pay lands. In a test, spending all of it left chequing below zero two weeks later, with no warning. Free to spend becomes the smaller of two figures:

  ```text
  month sum    = wiggle room - planned costs coming up - saved for bills - cushion
  lowest point = lowest projected chequing in the next six weeks - saved for bills - cushion
  ```

  The projection already exists. It assumes cards are paid today and budgets are spent evenly. The answer says which figure set the limit, and the date of the lowest point. Wiggle room doesn't change.
- **Missing spending (not built):** each time balances are recorded, Voltr compares them with the ones before. What chequing and savings gained or lost, less what cards added, should match pay received less spending logged. The rest is reported as unexplained: "chequing fell by 412.00, logged spending explains 340.00, 72.00 is not explained". Transfers between the owner's accounts cancel out. It's a note and never blocks an answer. Pending card purchases can throw it off for a day or two.
- **No answer from old data:** a balance is too old after 3 days, or once a payday has passed. The status is then `needs_update`, with no result and no subtotals, and each reason comes with the command that fixes it.
- **Errs low:** when records are incomplete, the figure is too low or carries a warning. What it can't detect is listed under Limits.

### Budget moves

- Move money between two lines in one step, with a reason. The total can't change, and a line can't drop below what's spent.
- Every change to a budget line is kept in a history that can't be edited: before, after, why and who.

### Recurring payments (not built)

Anything that repeats, such as rent, a phone bill, a subscription or a yearly fee, becomes a record of its own. Today it's only an amount inside a budget line, typed in by hand.

- **What's stored:** name, bill or subscription, amount (exact or roughly), first due date, how often (every N weeks, months or years), category, personal or household, the account that pays it, the names it goes by on statements, and an end date once cancelled. A price change keeps the old price for the months before it.
- **See them:** a list with the price, the next date, and what they cost per month and per year. `suggest` finds likely ones in past transactions, and nothing is added without a yes.
- **Know what's behind:** each payment is one of these:
  - `paid`: a logged transaction matches by statement name, amount (within 20%) and date (within 5 days).
  - `due_soon`: due in the next 7 days.
  - `late`: 3 days past due, with no match, and transactions are logged through that day.
  - `unknown`: past due, but transactions aren't logged that far. The answer asks for them instead of guessing.
  - A charge after the end date gets a warning, so a cancelled subscription that still charges shows up.
- **Saves up for rare bills:** a payment due every 3 months or longer is held back from free to spend a bit at a time, so a 600.00 yearly bill takes 50.00 a month. If it's added partway through, the amount is spread over the months left. The money stays in chequing. Each payment can turn this on or off, and the 3-month limit is a setting. Once the bill itself is counted in full, its savings are no longer held back as well.
- **Budgets follow:** a budget line becomes its recurring payments due that month plus an amount set by hand.
  - A new payment raises its line, and so the total, from the month it starts. A payment that's already part of the budget is added with `--already-in-budget`, which takes it out of the hand-set part, so the total stays the same.
  - A rare bill raises its line only in the month it's due.
  - When a charge doesn't match the stored price, Voltr points it out. The price and the budget change only after a yes.
  - Past months never change. Each change goes in the budget history.
  - A payment whose category has no budget line is listed as such and counted as a planned cost.
- **Forecast:** it uses the real months and prices of these payments.

Planned costs that repeat, such as rent, move here. `costs` keeps the one-offs.

### Goals and forecast

- **Goals:** target (in pieces if useful), order, when they're bought, running costs afterwards, and a private flag. Progress is a real account balance, never a typed figure.
- **Forecast:** month by month from the records Voltr already has, plus salary, deductions, tax tables by year and the owner's assumptions. Each assumption is tagged confirmed, assumed or rough, and every forecast lists the unconfirmed ones it rests on.
- **Scenarios:** named lists of changes to the plan, stored as data. They can be compared, combined with one-off what-ifs, and survive edits to the plan.
- **Plan against actual:** save a baseline and compare it with what happened, whole months only. A figure that can't be compared fairly, such as take-home while a pay isn't marked received, is left empty with the reason.
- **Old balances:** the forecast still answers, and says first that it's rough and which balance to record.
- **Original or corrected numbers:** the engine reproduces the old page to the cent. Nine corrections (tax tables by year, enhanced CPP and others) can be switched on, for one forecast or for good.

### Dashboard

- The cash position is the first thing on the page: wiggle room, free to spend and the sum behind them.
- A goals and forecast page with charts, scenarios and what-if sliders that never save. The dashboard stays view-only, and private goals never appear on it by name or amount.

## Data Model

Three migrations are built. Everything reads from one set of facts: the forecast has no copy of balances, pay dates, budgets or costs.

- **Cash:** `account`, `balance_snapshot`, `transaction_checkpoint`, `income_source`, `paycheque`, `set_aside_rule`, `planned_cost`, `planned_cost_occurrence`, `cash_settings`.
- **Budget history:** `budget_change`.
- **Plan:** goals (`goal`, `goal_part`, `goal_earmark`, `goal_follow_cost`, `goal_prerequisite`), payroll (`payroll`, `salary_rate`, `match_tier`, `pay_deduction`, `payroll_year_to_date`), assumptions (`plan_assumption`, `plan_correction`, `spending_rise`, `spending_rise_rate`, `registered_room`, `registered_limit`, `yearly_refund`), `scenario`, baselines (`plan_snapshot` and its months and goals), and public tax tables (`tax_year`, `tax_bracket`, `tax_health_premium`).

Recurring payments would add a fourth migration:

- `planned_cost` gains the kind, a unit for the repeat (weeks, months or years), whether the amount varies, and the saving choice.
- `planned_cost_name` holds the statement names, and `planned_cost_price` holds each price with its start date.
- `budget_line` stores its recurring part and its hand-set part. Existing lines start as all hand-set, so no total changes.
- `cash_settings` gains the 3-month limit.

What's saved for a bill and what's unexplained are worked out when needed, not stored.

Balances and checkpoints are only ever added, so history stays true. Repeating pays and costs are worked out when needed, and only the ones someone touched have a row.

The first migration also changes existing data: transactions stored at exactly midnight UTC are dates without a time, and move to noon in Toronto. Budget months are then cut in Toronto time. Reports come out the same.

## Decisions

- Approvals, protected budget lines and a separate key for the agent are out of scope. "Ask first" stays in the agent's own instructions.
- A new recurring payment raises the budget total instead of shrinking the rest of its line.
- Budgets stay monthly and start fresh each month, based on the usual pay. Envelope budgeting, where only money already in the bank can be budgeted, was considered and left out.
- There's no "can I afford X" command: it's `freeToSpend` minus the amount.
- Changing jobs doesn't reorder goals automatically. The owner or the agent changes the plan, and a scenario can hold it until then.
- Voltr never guesses silently. If it assumes a purchase paid a bill, it says so and gives the command that confirms it.

## Limits

- Spending that hasn't been logged since the last balance can't be seen, and neither can a wrong amount or date on a recent transaction. Both clear up with the next balance. The missing-spending check would point out the gap then, not before.
- A purchase logged by date alone, before it's made and before that day's balance, looks like one the balance already includes. Free to spend is then too high by that amount, with no warning. Logging it with a time avoids this.
- Balances are typed in. SimpleFIN (`add-simplefin-sync`) could fill `balance_snapshot` with source `import`.
- Pay in the cash position is a net amount per job. Only the owner's main salary is worked out from gross.
- Scenarios name budget lines, because a line has no identity that lasts across months. Renaming a line marks the scenario as broken, with the reason.
- With private goals hidden, monthly figures that include a private goal's running costs are left out. Chequing and savings totals still include those goals, so an amount can sometimes be worked out from them.
- Money saved isn't compared with the plan when the plan has a second income, because shared spending can't be split fairly.
- Amounts on transactions are still stored as `real` and rounded to the cent when read.
- Taxes cover Ontario, with published figures for 2026 and 2027.
