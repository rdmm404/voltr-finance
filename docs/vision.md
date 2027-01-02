# Vision

This document explains why Voltr Finance exists, what it aims to do, and what it does not do. See [docs/architecture/overview.md](architecture/overview.md) for how it works today, and [docs/roadmap.md](roadmap.md) for planned work.

## Purpose

Voltr Finance is the authoritative ledger for my personal and household money. It records transactions, monthly budgets, recurring bills, accounts, pay, and planned costs. It calculates the exact numbers needed to answer "can I afford this?" without mental math or spreadsheets.

I built it because I did not want to pay for existing budgeting tools. None of them offered automatic bank sync in Canada, which I would have paid for. If I have to configure a tool to fit how I budget, I prefer to build my own with agents and own it.

Both I and Voltio use Voltr Finance. I use the CLI and the read-only dashboard, and Voltio calls the CLI. Voltio reasons about priorities and trade-offs. Voltr stores the records, enforces the rules, and runs the math.

## The problem

- **Budgets alone do not answer "can I afford this?".** A budget line can show money left while chequing is about to dip below a card payment, or while a yearly bill is due next month. An honest answer needs balances, upcoming pay, card due dates, bills, pockets, and a cushion together.
- **Recurring bills and variable spending work differently.** Rent and subscriptions are fixed obligations with due dates and statement charges. Groceries and dining are variable monthly caps. Mixing both into one number hides whether a bill was paid or whether variable spending drifted.
- **Stale records produce wrong answers.** Missing transactions, unconfirmed paydays, and unchecked bank balances corrupt any affordability calculation.
- **Manual entry creates lag.** Typing transactions from bank screenshots works, but it delays visibility after spending occurs.

## Who it is for

Right now it is only for me. Once my partner starts working again, she will hopefully join for her own and shared finances. Several choices follow from this single-household scope: one installation-wide API key, a private dashboard behind Authelia on the home network, CAD formatting, and Ontario payroll and tax rules.

I do not plan to publish or maintain it for other people to self-host. I still keep the architecture clean because I like building software that way.

## Principles

- **Use exact math.** Monetary values use `NUMERIC(12,2)` in PostgreSQL and integer cents in calculations. Account balances come from an opening reading plus logged events, not a cached total.
- **Refuse to guess on stale data.** When bank checks, transaction checkpoints, or pay confirmations are overdue, `cash position` returns `needs_update` and lists the commands to fix each gap.
- **Err low when uncertain.** Incomplete records, unlinked bill payments, and accountless spending block the result, lower `freeToSpend`, or emit a warning.
- **Keep boundaries strict.** Application packages import neither HTTP nor PostgreSQL. The CLI calls `/v1` and never opens a database connection. The dashboard runs in the same process as a read-only adapter.
- **Keep history intact.** Readings, checkpoints, budget changes, and soft-deleted transactions remain in the database rather than being overwritten.
- **Separate calculation from policy.** Rules like "ask before moving rent or savings" belong in Voltio, not in Voltr's core write endpoints.
- **Choose simple tools first.** The server uses Go's standard HTTP library, server-rendered HTML with no JavaScript, and PostgreSQL without an ORM.

## What it does not do

- **Move real money.** Voltr records transfers and suggests them. It never initiates real bank transfers or payments.
- **Run an AI agent inside the finance server.** The old Discord and Genkit bot is gone. Assistant logic lives in Voltio.
- **Use envelope budgeting.** Monthly budgets start fresh each month based on normal pay. They do not require every budgeted dollar to sit in chequing already.
- **Allow browser writes without application auth.** The dashboard stays read-only until application authentication, per-owner authorization, audit identity, and CSRF protection exist.
- **Convert currencies.** All amounts are CAD. The schema has no currency column and performs no conversion.
- **Overwrite balances on a bank check.** A bank check reports the difference. It never replaces the derived balance without an explicit adjustment or missing entry.

## Long-term aim

Build one reliable ledger and planning tool built for my own finances. Anything finance-related is on the table, even unusual features that only make sense for me. It will cover daily spending, cash flow, recurring bills, multi-year goals, and automatic bank sync. On the dashboard, the main goal is making reads much better, with some write support later.

A year from now, Voltr Finance works if:

- Tracking my spending is simple and requires little effort.
- On each purchase, I know I can afford it, or if I cannot, I see its exact impact on my financial goals.
