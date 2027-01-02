---
status: accepted
---

# Derived account balances, explicit transfers, and internal pockets

Chequing, credit card, and savings accounts do not store a mutable running balance. Each starts from one opening `account_reading`, and Voltr computes its current balance from all later transactions, transfers (`account_transfer`), received paycheques, and accepted adjustments (`account_adjustment`). Investment accounts are the exception: market values move independently of cash flow, so they store typed readings with dates and accept only transfers.

Bank checks (`account_reading`) record what the bank shows and report the difference against the derived balance without overwriting it. Pockets are named parts of a chequing or savings account (`account.parent_id`) that the bank never sees. If an account falls below the sum of its pockets, pockets cover the shortfall dynamically (pockets without a due date first, then pockets due last) without writing synthetic transfers, while `freeToSpend` drops below zero and emits a warning.

## Consequences

- Balances cannot drift from the ledger, and fixing a missed transaction or wrong amount automatically resolves a bank-check difference or pocket shortfall.
- Credit card payments are always transfers rather than transactions, which prevents double-counted spending.
- Every transaction after an account's opening date must name its account so balances stay complete.
- Readings and checkpoints are append-only, preserving audit history.
- Split transfers do not exist. One bank transfer covering several pockets is logged as it happened at the bank, then divided between pockets inside the destination account.
- Unlogged spending stays invisible until the next bank check, so `cash position` enforces a check interval (default 14 days) and transaction checkpoint freshness (default 3 days).

## Considered options

- **Store a mutable balance column updated on every write.** Simple to read, but prone to drift under edits, soft deletes, restorations, and backdated entries.
- **Overwrite the balance on every bank check.** Hides missing or mistyped transactions instead of showing the difference.
- **Log automatic cover transfers when an account overspends its pockets.** Creates noisy synthetic transfers that must be reversed if spending is corrected later.
- **Envelope budgeting (budgeting only money already in the bank).** Requires a different mental model than monthly pay-based budgets and was left out.
