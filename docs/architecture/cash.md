# Architecture: cash position

The cash packages (`internal/app/cash`, `internal/app/payroll`, `internal/postgres/cash`, `internal/postgres/recurring`) track accounts, pay, recurring bills, one-off planned costs, pockets, and a 42-day chequing projection to calculate how much money is safe to spend right now.

## Accounts, pockets, and derived balances

Voltr does not store a mutable running balance for chequing, card, or savings accounts ([ADR 0004](../adr/0004-derived-balances-and-pockets.md)):

- **Opening reading and events.** Each account starts from one opening `account_reading`. Every later transaction, transfer, received pay, and accepted adjustment updates the derived balance. Nothing can be dated before the opening reading.
- **Investments.** Investment accounts store typed readings with dates because market prices move independently of cash flow. Only transfers move cash into or out of an investment account.
- **Transfers.** `account_transfer` rows record moves between one user's own accounts or pockets. Paying a credit card is always a transfer, never a transaction, so spending is not counted twice.
- **Bank checks.** `account_reading` rows record what the bank shows and report the difference (`bank - logged`, where positive on a card means owed). Logging missing entries clears the difference automatically. You can also record an explicit `account_adjustment` with `accounts accept` (and undo it later).
- **Pockets.** Pockets are named parts of a chequing or savings account (`account.parent_id`). The bank sees only the parent account, so bank checks compare the whole parent account. Pocket names must be unique only inside their parent account (for example, `Chequing/Trip` and `Buffer/Trip`).
- **Overspending cover.** Money outside pockets cannot drop below zero. If an account holds less than the sum of its pockets, pockets cover the shortfall dynamically: pockets without a due date first, then pockets due last. That shortfall lowers `freeToSpend` below zero and emits a `pockets_short` warning. Because cover is computed rather than logged, fixing the spending undoes it.

## Pay and Ontario payroll

A pay source (`income_source`) defines a repeating schedule (`biweekly`, `monthly`, and others) or loaded payroll dates (`paycheque`), with either a fixed take-home amount or a yearly salary (`salary_rate`).

For salary-based sources, `internal/app/payroll` calculates each pay's net take-home from gross pay using Ontario income tax, CPP, and EI rules. When CPP and EI reach their annual maximums, later pays in the year increase automatically. The calculation also applies retirement contribution percentages, fixed deductions (`pay_deduction`), and an optional `--withholding-scale` adjustment. Employer match tiers are shown for reference and never counted as take-home. Tax rules cover 2026 and 2027, and later years reuse 2027.

When a payday passes, mark it either **received** (adds the net amount to chequing and fills this month's chequing pocket shares) or **waiting** (holds for the rest of that day and keeps the pay counted as coming, except on the last day of the month).

## Recurring bills and planned costs

Recurring bills, subscriptions, and one-off planned costs share the `planned_cost` table, separated by whether a recurrence interval is set:

- **Decoupled from manual budget lines.** Adding, editing, repricing, skipping, or ending a recurring bill never modifies `budget_line` allocations ([ADR 0005](../adr/0005-decouple-recurring-bills-from-budget-lines.md)). Bills with a category appear under that category in budget reports and on the dashboard. Unpaid bills count directly in `plannedCosts` in `cash position`.
- **Paid only by transactions.** A bill matches a transaction whose description carries its name as whole words or matches its case-insensitive `statement_pattern` regex, within 20% of the amount and 5 days of the due date. Smaller transactions with the name and category count as partial payments. You can also link one or more transactions by hand across household members (`planned_cost_payment`), or unlink a wrong match (`planned_cost_unlinked`) so Voltr does not match it again. One-off costs are never paid by name alone; `cash position` asks you to confirm.
- **Price history.** `planned_cost_price` stores each price from its effective date and preserves earlier due dates at the old price.
- **Bill states.** Each bill is `paid`, `partly_paid`, `due_soon` (within 7 days), `upcoming`, `late` (more than 3 days past due with transactions reviewed through that date), `unknown` (past due without a recent checkpoint), or `ended`.
- **Budget month.** A bill payment counts in its bill's budget month (including `budgetMonthOffset`, such as `--next-month-budget`) regardless of the calendar day it left the account. It is excluded from manual budget line actuals and unmapped spending.

## Saving ahead

One-off costs and infrequent bills (by default, amount of 100 or more and interval of 3 months or longer, configurable in `cash_settings`) save a monthly share from the month added (or last due) through the month before due:

- **In chequing.** Each saved-for item gets its own pocket. `pay receive` fills this month's shares in earliest-due order. Until pay lands, chequing holds the unallocated share back. Paying the cost empties its pocket, and once done any remainder returns to chequing and the pocket closes. Moving money out of a pocket reduces or skips that month's share and spreads the remaining gap over the months left (except in the final month before due).
- **In savings.** A cost can target a pocket in a savings account instead. Because Voltr cannot move bank money, chequing holds the share until you log a transfer. `suggestedTransfers` recommends the transfer (up to what chequing can spare before the next pay), or recommends a transfer back if chequing or a card paid the cost.

## Free-to-spend calculation and projection

```text
unbudgetedCash = chequing + pay still coming this month - owed on cards
                 - spending that names no account - left in each budget line
thisMonth      = unbudgetedCash - planned costs through the horizon
                 - saved for bills and costs - cushion
lowestPoint    = lowest projected chequing over 42 days, from the next card
                 payment on - saved for bills and costs - cushion
freeToSpend    = min(thisMonth, lowestPoint)
```

- **Horizon.** The end of the current month, or `upcoming-costs-days` (default 14) from today if later.
- **Overspent budget lines.** Each overspent line counts as zero in `left in each budget line`.
- **42-day projection.** Each card's balance leaves chequing on its `paymentDay` (default: last day of the month). Remaining budgeted spending is assumed to go on the card paid next. Planned costs leave from their paying account. `lowestPoint` starts at the next card payment because a card purchase today does not leave chequing before then. If chequing drops below the cushion before that payment, Voltr emits a `low_before_card_payment` warning.
- **`chequingBreakdown`.** Lists where every dollar in chequing is assigned (cards, bills and costs, budgets, saved-for pockets, cushion, lowest-point reserve, and free to spend, with remaining pay this month as a negative line). The lines always sum to the chequing balance.

## Freshness gates and warnings

Voltr refuses to guess from stale records. When any blocker is active, `status` is `needs_update`, computed figures and `projection` are omitted or `null`, and `reasons` lists each blocker with the exact `fix` commands to run:

- **Blockers.** `no_chequing_account`, `missing_balance`, `check_due` (chequing or card unchecked for more than `bank-check-every-days`, default 14), `confirm_pay`, `confirm_payment`, `missing_budget`, and `transactions_incomplete` (checkpoint older than `transactions-stale-after-days`, default 3).
- **Warnings.** Leave figures in place and include `fix` commands where actionable: `balance_difference`, `transactions_without_account`, `card_payment_not_logged`, `low_before_card_payment`, `price_changed`, `charged_after_end`, `may_be_paid`, `partly_paid`, `pockets_short`, `pocket_gave_too_much`, `overdue_cost`, `pay_waiting`, `pay_may_have_landed`, `taken_as_in_opening`, `same_day_as_opening`, and `savings_check_due`.

## Known limits

- Unlogged spending and wrong amounts remain invisible until the next bank check. Two equal and opposite mistakes on one account cancel out.
- A household member's spending uses shared household budget lines without moving another member's account balances.
- If a card's payment day passes without a logged transfer, Voltr assumes its full balance leaves chequing today and emits a warning.
- An unrecognised bill charge can make `lowestPoint` temporarily high by what remains in that category's budget line, and a paid-but-unlinked saved cost can overstate `lowestPoint` by its pocket balance. Warnings prompt you to link the payment.
- Take-home pay assumes a salary ran since January for annual CPP and EI maximums, so mid-year job starts cap out early.
- When chequing or a card pays a cost saved for in savings, Voltr suggests the transfer back for about two months.
