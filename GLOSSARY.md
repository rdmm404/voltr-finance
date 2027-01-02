# Voltr Finance glossary

Shared terms for Voltr Finance. This file defines project language, not database schemas or API contracts.

## Systems and boundaries

**Voltr (Voltr Finance)**:
The finance system that stores financial records, runs calculations, and applies explicit updates.
_Avoid_: Voltio when referring to the finance system.

**Voltio**:
The personal assistant that discusses priorities, captures transactions, and calls Voltr through `voltr-finance`. Voltio gives advice. Voltr stores the authoritative records.

## Scope and ownership

**Personal scope**:
Transactions authored by one user with no `household_id`, and monthly budgets owned by that `user_id`.

**Household scope**:
Transactions with a `household_id`, and monthly budgets owned by that `household_id`. A household member's spending counts against shared household budget lines, and it does not change another member's account balances.

## Transactions

**Transaction**:
A recorded expense (positive decimal amount) or credit or refund (negative decimal amount) stored as `NUMERIC(12,2)`. Each transaction has an author, a timestamp, and optional household, category, and account references.

**Budget month**:
The calendar month (`YYYY-MM` in `America/Toronto`) in which a transaction counts against a budget. A transaction linked to a bill or planned cost uses that item's budget month. Other transactions use the month of their date, unless `budgetMonth` overrides it.

## Budgets and bills

**Budget**:
A monthly snapshot owned by one user or one household. Reading a missing month never creates it. Ensuring a missing month copies manual lines and category mappings from the latest earlier budget for that owner.

**Budget line**:
A manual cap for variable spending inside a monthly budget. A budget line maps to zero or more categories, and each category maps to at most one line per budget.

**Unmapped spending**:
Active in-scope transactions in a budget month that do not pay a recurring bill and do not map to any budget line. This includes uncategorized transactions.

**Recurring bill**:
A repeating obligation or subscription stored as a `planned_cost` with a recurrence interval. Only linked or matched transactions pay a recurring bill. Budget reports and the dashboard group recurring bills by category separately from manual budget lines.

**Planned cost**:
A one-off upcoming expense stored as a `planned_cost` without a recurrence interval. You can save for a planned cost ahead of time in a pocket.

**Budget move**:
An atomic transfer of allocation from one manual budget line to another in the same budget. A budget move keeps the budget total the same and cannot lower a line below its actual spending. Voltr records each move in `budget_change`.

## Accounts and cash

**Account**:
A user's financial container of kind `chequing`, `card`, `savings`, or `investment`. Voltr derives chequing, card, and savings balances from one opening reading plus all later transactions, transfers, received pay, and accepted adjustments. Investment accounts store typed readings.

**Pocket**:
A named part of a chequing or savings account set aside for a cost or goal. The bank sees only the parent account.

**Transfer**:
A movement of money between one user's own accounts or pockets, including credit card payments. Transfers never count as spending.

**Bank check**:
A recorded reading (`account_reading`) of what the bank shows for an account. Voltr compares the check against its derived balance to find missing entries. A bank check never overwrites the derived balance.

**Cash position**:
The current-month calculation that reports how much money is safe to spend (`freeToSpend`). It combines accounts, expected pay, unpaid recurring bills and planned costs, remaining manual budgets, pockets, the cushion, and a 42-day chequing projection.

**Unbudgeted cash**:
Chequing balance plus pay still coming this month, minus card balances, minus spending without an account, minus remaining manual budget lines. Overspent lines count as zero.

**Free to spend**:
The smaller of `thisMonth` and `lowestPoint`. `thisMonth` is unbudgeted cash minus planned costs through the horizon, minus money saved for bills and costs, minus the cushion. `lowestPoint` is the lowest projected chequing balance over 42 days from the next card payment onward, minus money saved for bills and costs, minus the cushion.

**Horizon**:
The cutoff date for upcoming planned costs in `thisMonth`. It is the end of the current month, or `upcoming-costs-days` (default 14) from today if later.

**Cushion**:
A configured minimum chequing balance that `freeToSpend` leaves untouched.
