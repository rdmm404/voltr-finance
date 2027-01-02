---
status: accepted
---

# Decouple recurring bills from manual budget lines

Initially, recurring bills wrote a `recurring_amount` into matching `budget_line` rows so a budget line combined fixed recurring obligations with a hand-set variable cap. That coupled two separate concepts. Adding, repricing, skipping, or ending a bill mutated budget allocations, and a category shared by a recurring bill and variable spending hid whether variance came from the bill or from variable spending.

Under the current model (Model A, migration `20270102000000_decouple_recurring_from_budgets.sql`), `budget_line.recurring_amount` is removed:

- **Manual budget lines.** Track only variable spending caps.
- **Recurring bills.** Tracked independently in `planned_cost` and never mutate `budget_line` rows.
- **Bill payments.** Transactions matched or linked to a recurring bill count against that bill in the bill's budget month (respecting `budgetMonthOffset`) and are excluded from manual budget line actuals and unmapped spending.
- **Reports and dashboard.** Display recurring bills grouped by category in a dedicated **Recurring bills** section on the dashboard, and as `bills` and `billCategories` in the budget report, alongside separate and combined monthly totals.
- **Cash position.** Unpaid recurring bills count directly in `plannedCosts`.

## Consequences

- Editing, repricing, skipping, or ending a recurring bill never changes past or current manual budget lines.
- Variable spending caps stay comparable month to month, while fixed obligations remain visible in the same monthly report and dashboard.
- Monthly budgets remain pay-based snapshots that copy manual lines when ensured, rather than recalculating from recurring bills.
- Reports carry three sets of totals (`allocation`, `actual`, and `remaining` for manual lines; `bills*` for recurring bills; and `combined*` for the full month) so callers can inspect either view or both.

## Considered options

- **Fold `recurring_amount` into `budget_line.allocation_amount` (the earlier design).** Kept one total per line, but required syncing bills into budgets on every edit and complicated `--already-in-budget` behavior when copying months.
- **Treat recurring bills as ordinary manual budget lines.** Loses due-date tracking, statement-pattern matching, partial payment linking, late and unknown status detection, and saving-ahead pockets.
