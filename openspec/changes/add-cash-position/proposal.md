## Why

Voltr records transactions and budgets, but can't answer "can I afford this?". It doesn't know what's in the bank, what's owed on cards, what pay is coming or which costs are due, so the owner works it out by hand.

This adds the cash position. The API and CLI come first, mainly for an AI agent that acts for the owner. The dashboard shows the same figures.

Goals and forecasts are a separate proposal, `add-forecast`, on the `overhaul/forecast` branch. It reads what this one stores. Nothing here depends on it.

## Status

Built and tested on the `overhaul/cash` branch. Not merged or deployed.

## What Changes

### Accounts, tracked end to end

- **Derived balances:** chequing, cards and savings each start from one opening balance, and everything logged after that moves it. History before the opening isn't reconstructed, and older transactions stay without an account. No running total is stored, so it can't drift.
- **Every transaction names its account** from the day after a chequing account or card is opened. Nothing on an account can be dated before its opening. On the opening day itself, naming the account means "after the opening", and leaving it out means "already in it".
- **Pockets:** chequing and savings accounts can have pockets, each a part of the account kept for something. An account's balance includes them, and the bank sees only the account, so a check compares the whole of it. Nothing has to name a pocket: what names the account uses the money outside them. A name only has to be free within its account, so chequing and savings can both have a Trip (`savings/trip`).
- **Overspending:** money outside the pockets is never below zero. When an account has less than its pockets should hold, they cover for it: first those without a due date, then the ones due last. Free to spend goes below zero by that much, and the answer names the pockets and the cause. The next money in puts it back, or the owner accepts it with a transfer out of the pocket. The cover is worked out and never logged, so correcting the spending undoes it.
- **Transfers:** card payments and moves between the owner's accounts are logged as transfers. A card payment never counts as spending.
- **Investments keep typed values,** each with its date, because the market moves them. Only transfers go in or out.
- **Bank check every 14 days:** the owner enters what the bank shows, and Voltr reports the difference per account. They log what's missing, and the difference clears by itself, or accept it as an adjustment, which can be undone. A check never replaces a balance and can't be dated before the last one. After 14 days without one on chequing or a card, the status is `needs_update`. For savings and investments it's only a note.
- **Each account shows its last check** and how many transactions came after it.
- **Records must be recent:** transactions have to be logged through a day in the last 3 days, and a payday that has passed has to be marked received or waiting.

### Cash position

- **Pay:** a repeating pattern per job, or the real payroll dates loaded ahead of time. A job has a yearly salary, and the take-home of each pay is worked out from it: Ontario income tax, CPP and EI with their yearly maximums, retirement savings and fixed deductions. A raise is another salary from a day on. A job without a salary has a fixed take-home.
- **Planned costs:** one-off costs, inside or outside a budget, paid from chequing, a card or savings. An amount that is only about right can be marked `rough`.
- **Saving ahead:** a one-off cost, or a bill due every 3 months or longer, is saved for a share a month if it's 100 or more. Saving starts right away, or in a month the owner picks. Each gets its own pocket in chequing. The share is what's still missing over the months left, and it goes in when the month's first pay is marked received, soonest due first. Until then chequing holds it back. Paying the cost takes the money out of the pocket, and once the cost is done, what's left goes back and the pocket closes.
- **Saving in a savings account:** a cost can use a pocket there instead. Voltr can't move that money, so chequing holds the share until the transfer is logged, and the answer suggests it, up to what chequing can spare before the next pay. When chequing or a card paid the cost, it suggests the transfer back.
- **A tight month:** taking money back out of a pocket is how a month is skipped or made smaller, and the months left share what's missing. A preview shows the new share and what next month would have left, and says so when that isn't enough.
- **Where chequing is going:** a list of what the money in chequing is for, which always adds up to the balance.
- **Two results:**

  ```text
  unbudgeted cash = chequing + pay still coming this month - owed on cards
                    - what's left in each budget line (an overspent line counts as zero)
  month sum       = unbudgeted cash - planned costs coming up - saved for bills and costs - cushion
  lowest point    = lowest projected chequing - saved for bills and costs - cushion
  free to spend   = the smaller of month sum and lowest point
  ```

  Planned costs count through the end of the month, or 14 days ahead if that's later. Next month's pay is shown and counts only in the projection. The answer says which figure set the limit, and the date.
- **The projection covers 42 days.** Each card has a payment day (the last day of the month by default), and what it owes leaves chequing then. Budgeted spending is assumed to go on the card that's paid next. Planned costs leave from the account that pays them.
- **The lowest point starts at the next card payment,** the earliest one with several cards, because a card purchase made today doesn't touch chequing before then. If chequing is projected below the cushion before that, the answer warns with the date and amount.
- **No answer from old data:** the status is `needs_update`, with no result and no subtotals, and each reason comes with the command that fixes it.
- **Errs low:** when records are incomplete, the figure is too low or carries a warning. What it can't detect is listed under Limits.

### Budget moves

- Move money between two lines in one step, with a reason. The total can't change, and a line can't drop below what's spent.
- Every change to a budget line is kept in a history that can't be edited: before, after, why and who.

### Recurring payments

Anything that repeats, such as rent, a phone bill, a subscription or a yearly fee, is a record of its own instead of an amount inside a budget line.

- **What's stored:** name, bill or subscription, amount (exact or roughly), first due date, how often (every N weeks, months or years), category, personal or household, the account that pays it, the pocket it's saved up in, a pattern for what statements call it, and an end date once cancelled. A price change keeps the old price for the months before it.
- **See them:** a list with the price, the next date, and what they cost per month and per year. `suggest` finds likely ones in past transactions, and nothing is added without a yes.
- **Only transactions pay a bill:** one matches by name or statement pattern, amount (within 20%) and date (within 5 days), or is linked by hand. A bill can be paid in several parts, by more than one member of the household, and each transaction pays one bill. A person can say that nothing more is coming, or skip a date someone else paid. A transaction matched by mistake can be unlinked, and isn't matched to that bill again. The payment counts in the budget month of the bill, whatever day the money left, in free to spend and in the budget report alike.
- **Any transaction can name its budget month:** groceries bought in December for January count in January's line, while the card owes for them from the day they were bought. Without one, a payment of a bill counts in the bill's month and the rest in the month of their date.
- **Know what's behind:** each payment is one of these:
  - `paid`: its transactions add up, or it was closed.
  - `partly_paid`: past due with only a part paid.
  - `due_soon`: due in the next 7 days.
  - `late`: more than 3 days past due, with no match, and transactions are logged through then.
  - `unknown`: past due, but transactions aren't logged that far. The answer asks for them instead of guessing.
  - A charge after the end date gets a warning, so a cancelled subscription that still charges shows up.
- **Saves up for rare bills:** as under Saving ahead. If one is added partway through, the amount is spread over the months left. Each payment can turn this on or off, and both limits are settings. Once the bill itself is counted in full, its savings are no longer held back as well.
- **Budgets follow:** a budget line is its recurring payments due that month plus an amount set by hand.
  - A new payment raises its line, and so the total, from the month it starts. `--already-in-budget` takes it out of the hand-set part, so the total stays the same.
  - A rare bill raises its line only in the month it's due.
  - When a charge doesn't match the stored price, Voltr points it out. The price and the budget change only after a yes.
  - Past months never change. Each change goes in the budget history.
  - A payment whose category has no budget line is listed as such and counted as a planned cost.
- **Shared budgets:** another member's bills on a household line count in the months they fall due. The list shows only the user's own payments.

### Dashboard

- The cash position is the first thing on the page: free to spend, unbudgeted cash, where the money in chequing is going and the sum behind it all, with bills and subscriptions beside it.
- The dashboard stays view-only.

## Data Model

Two migrations: 18 new tables, two new columns on `transaction` and one on `budget_line`.

- **Accounts:** `account` (a pocket names the account it's in), `account_reading` (openings, checks and typed values), `account_adjustment` (accepted differences), `account_transfer` (with the pay that filled a pocket, if one did), and `transaction.account_id`, which only fits an account of the transaction's author.
- **Pay:** `income_source`, `payroll`, `salary_rate`, `match_tier`, `pay_deduction`, `paycheque`.
- **Cash:** `transaction_checkpoint`, `cash_settings`.
- **Costs, bills and subscriptions:** `planned_cost`, `planned_cost_price` (every price, from the day it starts), `planned_cost_occurrence`, `planned_cost_payment` (the transactions that paid a due date), `planned_cost_unlinked` (transactions that only look like a payment).
- **Budgets:** `budget_change`, `budget_line.recurring_amount`, and `transaction.budget_month` (empty unless a person named one). `allocation_amount` stays the total, and existing lines start as all hand-set.

Readings and checkpoints are only ever added, so history stays true. Balances, differences, payment matches, repeating dates, take-home and monthly shares are worked out when needed, not stored. What's in a pocket is the sum of its transfers, less what its cost was paid.

The first migration also changes existing data: transactions stored at exactly midnight UTC are dates without a time, and move to noon in Toronto. Budget months are then cut in Toronto time. Reports come out the same.

## Decisions

- Approvals, protected budget lines and a separate key for the agent are out of scope. "Ask first" stays in the agent's own instructions.
- A new recurring payment raises the budget total instead of shrinking the rest of its line.
- Budgets stay monthly and start fresh each month, based on the usual pay. Envelope budgeting, where only money already in the bank can be budgeted, was considered and left out.
- There's no "can I afford X" command: it's `freeToSpend` minus the amount.
- Voltr never guesses silently. If a purchase may have paid a bill, it asks and gives the command that confirms it.
- Everything saved for a cost is in a pocket, in chequing or savings. Chequing's are filled automatically when pay comes. Savings accounts are real accounts, so there Voltr only suggests the transfer.
- Naming a pocket is never required. Forgetting to goes unnoticed while there's money outside the pockets, and free to spend is then too low, not too high.
- There are no split transfers. One bank transfer for two pockets is logged as it happened, and then divided inside savings.
- Costs under 100 aren't saved for unless asked. The amount is a setting.
- Skipping a month isn't a record of its own. It's money taken back out of the pocket.

## Limits

- Spending that hasn't been logged can't be seen, and neither can a wrong amount. The next bank check shows both as a difference.
- Two mistakes that cancel out on one account leave no difference to see.
- A household member's spending never moves the owner's balances. It uses up shared budget lines.
- If a card's payment day passes and no payment is logged, all it owes is taken to leave chequing today, with a warning.
- When a logged charge may be a bill that isn't recognised, the lowest point can be too high by what's left in that bill's budget line. The answer warns, and linking the charge settles it.
- A refund that was never logged, on a card that's already overpaid, can make the lowest point too high by at most the refund. The bank check shows the difference.
- `--already-in-budget` needs the payment to be in this month's budget, because next month's budget copies the part set by hand.
- Readings are typed in. SimpleFIN (`add-simplefin-sync`) could fill `account_reading` with source `import`.
- A bill paid in the month after its budget month and not recognised makes unbudgeted cash too high by its amount until it is linked. Free to spend isn't affected, and the answer asks.
- In free to spend, a household transaction that pays another member's bill counts in that bill's budget month only when it is linked. The budget report also goes by the bill's name.
- Take-home assumes the salary was paid since January when it works out CPP and EI, so for a job that started mid-year they stop too early. The tax rules cover 2026 and 2027, and later years use 2027's.
- Money put in the pocket of a cost that's already paid, but not linked, can make the lowest point too high by that amount. The answer says that the cost is overdue or that a charge may have paid it, and linking the payment settles it.
- When a cost saved for in savings was paid from chequing or a card, the transfer back is suggested for about two months.
- Amounts on transactions are still stored as `real` and rounded to the cent when read.
