## Why

Long-term goals and forecasts live in a separate HTML page with its numbers typed into the code. Voltr already has the balances, pay, bills and budgets a forecast needs, so it can show where the plan leads without a second copy of them.

## Status

Built and tested on the `overhaul/forecast` branch, on top of `overhaul/cash`. Parked until the cash position is in use. Not merged or deployed.

## What Changes

### Goals and forecast

- **Goals:** target (in pieces if useful), order, when they're bought, running costs afterwards, and a private flag. Progress is a real account balance, never a typed figure.
- **Forecast:** month by month from the records Voltr already has, with each bill in its own month at its own price, plus salary, deductions, tax tables by year and the owner's assumptions. Each assumption is tagged confirmed, assumed or rough, and every forecast lists the unconfirmed ones it rests on.
- **Scenarios:** named lists of changes to the plan, stored as data. They can be compared, combined with one-off what-ifs, and survive edits to the plan.
- **Plan against actual:** save a baseline and compare it with what happened, whole months only. A figure that can't be compared fairly, such as take-home while a pay isn't marked received, is left empty with the reason.
- **Then and now:** compare a baseline with today's forecast: when each goal is funded and bought in both, and what changed in the plan. Baselines are also saved automatically, once a month and before the first change to the plan on a day. The monthly one waits up to a week if the position needs an update, and is marked rough if it still does. All are kept.
- **Old balances:** the forecast still answers, and says first that it's rough and which balance to record.
- **Corrected numbers:** nine corrections (tax tables by year, enhanced CPP and others) are on by default. With them switched off, for one forecast or for good, the engine reproduces the old page to the cent.

### Dashboard

- A goals and forecast page with charts, scenarios and what-if sliders that never save. Private goals never appear on it by name or amount.
- A menu to switch between it and the budget page.

## How it sits on the cash position

- **One way:** the forecast reads accounts, pay, bills, costs and budgets. The cash position never reads anything from the forecast, and works the same without it.
- **Database:** its own migration, 25 new tables. It changes no existing table. Goals can point at an account or a planned cost, and a payroll at a pay source.
- **CLI:** four groups of its own: `goals`, `forecast`, `scenarios` and `plan`. No cash command changes.
- **One exception to reading only:** `plan apply` can add or change pay sources, planned costs and bills. It uses the same service as the cash commands, so the same rules apply.

## Data Model

- **Goals:** `goal`, `goal_part`, `goal_earmark`, `goal_follow_cost`, `goal_prerequisite`.
- **Payroll:** `payroll`, `salary_rate`, `match_tier`, `pay_deduction`, `payroll_year_to_date`.
- **Assumptions:** `plan_assumption`, `plan_correction_off`, `spending_rise`, `spending_rise_rate`, `registered_room`, `registered_limit`, `yearly_refund`.
- **Scenarios:** `scenario`.
- **Baselines:** `plan_snapshot`, `plan_snapshot_month`, `plan_snapshot_goal`, `plan_snapshot_outcome`.
- **Public tax tables:** `tax_year`, `tax_bracket`, `tax_health_premium`.

Nothing here copies a balance, pay date, budget or cost.

## Decisions

- Changing jobs doesn't reorder goals automatically. The owner or the agent changes the plan, and a scenario can hold it until then.

## Open question

- 25 tables is a lot for what this stores. Keeping details that are only ever read together as JSON, and tax tables in code, would bring it to about 6: `goal`, `goal_earmark`, `payroll`, `plan_assumption`, `scenario` and `plan_snapshot`. Not decided. It's cheapest to do before this is merged.

## Limits

- Automatic baselines don't fire for changes made through budget or cash commands. The comparison still lists what changed.
- Only the owner's main salary is worked out from gross.
- Scenarios name budget lines, because a line has no identity that lasts across months. Renaming a line marks the scenario as broken, with the reason.
- With private goals hidden, monthly figures that include a private goal's running costs are left out. Chequing and savings totals still include those goals, so an amount can sometimes be worked out from them.
- Money saved isn't compared with the plan when the plan has a second income, because shared spending can't be split fairly.
- Taxes cover Ontario, with published figures for 2026 and 2027.
