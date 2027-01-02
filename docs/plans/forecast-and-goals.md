# Plan: goals and long-term forecast

This feature is built and tested on the `overhaul/forecast` branch on top of the cash position. It is parked until the cash position is proven in daily use, and it is not merged into `main` or deployed.

## Why

Long-term goals and multi-year forecasts currently live in a separate HTML page with numbers typed into code. Voltr already stores the balances, pay, recurring bills, planned costs, and budgets that a forecast needs. Building forecasting inside Voltr removes that second copy of the numbers.

## What it adds

### Goals, forecast, and scenarios

- **Goals.** Each goal has a target amount (optionally split into parts), priority order, target purchase timing, ongoing running costs afterward, prerequisites, and a private flag. Progress comes from real account balances, never a typed figure.
- **Forecast.** A month-by-month projection uses Voltr's live records: each bill in its own month at its own price, salary and deductions, Ontario tax tables by year, and explicit owner assumptions. Each assumption has a tag (`confirmed`, `assumed`, or `rough`), and every forecast lists the unconfirmed assumptions it uses.
- **Scenarios.** Named lists of plan changes are stored as data. You can compare scenarios, combine them with one-off what-ifs, and keep them across edits to the base plan.
- **Plan against actual.** Save a baseline and compare it with completed months. Any figure that cannot be compared fairly (such as take-home pay while a payday is unconfirmed) stays empty with a reason.
- **Then and now.** Compare a baseline with today's forecast to see when each goal is funded and bought in both, and what changed. Voltr also saves automatic baselines once a month and before the first plan change on a day. The monthly snapshot waits up to a week if the cash position needs an update, and marks itself rough if it still does.
- **Stale balances.** Unlike `cash position`, the forecast still runs when balances are old. It states up front that the result is rough and names which balance to record.
- **Corrected numbers.** Nine calculation corrections (per-year tax tables, enhanced CPP, and others) are on by default. Turning them off reproduces the legacy HTML page to the cent.

### Dashboard

- Add a goals and forecast page with charts, scenario comparison, and non-persistent what-if sliders.
- Hide private goals from the dashboard by name and amount.
- Add navigation between the budget dashboard and the forecast page.

### Integration boundary

- **One-way dependency.** The forecast reads accounts, pay, bills, costs, and budgets. The cash position never reads from the forecast and works the same without it.
- **CLI.** Four new command groups (`goals`, `forecast`, `scenarios`, `plan`) sit alongside the existing commands without changing them.
- **One write path.** `plan apply` can add or update pay sources, planned costs, and bills through the same cash application service and rules.

## Open question before merging

The branch currently adds 25 tables (`goal`, `goal_part`, `goal_earmark`, `goal_follow_cost`, `goal_prerequisite`, `payroll_year_to_date`, `plan_assumption`, `plan_correction_off`, `spending_rise`, `spending_rise_rate`, `registered_room`, `registered_limit`, `yearly_refund`, `scenario`, `plan_snapshot*`, `tax_year`, `tax_bracket`, `tax_health_premium`). Storing grouped details as JSON and keeping public tax tables in code would reduce this to about 6 tables (`goal`, `goal_earmark`, `payroll`, `plan_assumption`, `scenario`, `plan_snapshot`). Decide this before merging.

## Known limits

- Automatic baselines do not trigger for changes made through budget or cash commands. The comparison still reports what changed.
- Only the owner's main salary is calculated from gross.
- Scenarios reference budget lines by name because lines have no cross-month ID. Renaming a line marks the scenario broken with a reason.
- When private goals are hidden, monthly figures that include a private goal's running costs are omitted. Aggregate chequing and savings totals still include those goals.
- Money saved is not compared against the plan when a second income is present, because shared spending cannot be split fairly.
- Tax tables cover Ontario for 2026 and 2027.

This plan is done when the schema question is decided, `overhaul/forecast` is rebased onto current `main` (including decoupled recurring bills and modernized transactions), and the forecast page and CLI work against real data.
