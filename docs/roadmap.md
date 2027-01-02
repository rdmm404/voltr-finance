# Roadmap

This file lists planned work in expected order. See [docs/architecture/overview.md](architecture/overview.md) for what exists today, and [docs/vision.md](vision.md) for why. The order changes as priorities change.

## Done

- **Hexagonal API and thin CLI.** Replaced the old Discord and Genkit bot with one Go server (`/v1` bearer-authenticated JSON API) and a standalone REST-backed `voltr-finance` CLI.
- **Transactions, categories, users, households, and monthly budgets.** Added exact `NUMERIC(12,2)` amounts, `on` and `at` dates, JSON `null` patches, soft delete and restore, deterministic partial-success bulk mutations, monthly budget ensure-by-copy, budget moves with immutable history, and owner-scoped budget reports with explicit unmapped spending.
- **Cash position.** Added accounts with derived balances, pockets with computed overspending cover, transfers, bank checks and adjustments, jobs with Ontario payroll and tax calculations, recurring bills decoupled from manual budget lines, one-off planned costs, saving ahead, and 42-day free-to-spend projections.
- **Read-only dashboard.** Added a server-rendered `templ` and standalone Tailwind UI behind Authelia at `finance.nautilus.voltr.org`. It includes monthly Budgets and Cash & Forecast tabs, recurring bills grouped by category, and a zero-JS SVG 6-week chequing chart.
- **Legacy cleanup.** Dropped `llm_session` and `llm_message`, chat-platform identity columns (`discord_id`, `telegram_id`, `phone_number`, `whatsapp_id`, `guild_id`), `budget_line.recurring_amount`, and the `transaction_id` content hash.

## Next: goals and long-term forecast

This work is built and tested on the `overhaul/forecast` branch, and parked until the cash position has seen daily use. It adds goals, multi-month forecasting, saved scenarios, plan-against-actual baselines, and a dashboard forecast page without modifying the cash position.

Before merging, decide whether to reduce its 25 proposed tables to about 6 by storing grouped details as JSON and keeping tax tables in code. See [plans/forecast-and-goals.md](plans/forecast-and-goals.md).

## Then: automatic bank sync

Pull Canadian bank transactions automatically through SimpleFIN Bridge instead of entering every transaction from screenshots. The plan includes idempotent provider-ID upserts, pending-balance totals, and raw JSON retention for future categorization. See [plans/simplefin-sync.md](plans/simplefin-sync.md).

## Later

- **Itemized pending transactions.** Parse bank purchase alerts from push notifications or email, and match each one to its posted SimpleFIN transaction when it arrives.
- **Automatic transaction categorization.** Use stored raw bank payloads and past labels to suggest or assign categories.
- **Dashboard writes.** Design and add application authentication, per-owner authorization, durable audit identity, and CSRF protection before enabling browser mutations.

## Smaller items, not scheduled

- **Scoped API keys.** Replace the single installation-wide bearer key with per-client or per-user keys (such as a restricted key for Voltio) if prompt-level rules stop being enough.
- **Tax tables past 2027.** Ontario payroll rules currently cover 2026 and 2027, and reuse 2027 for later years. Add newer tables when published.
- **Mid-year job start CPP and EI.** Payroll currently assumes a salary ran from January when checking annual CPP and EI maximums. Support year-to-date carry-in (already explored on the forecast branch).
- **CI branch list cleanup.** Remove the old `rewrite-hexagonal-api` branch trigger from `.github/workflows/ci.yml`.

## Someday

- **Investment tracking.** Track holdings, returns, and contribution room beyond typed balance readings.
- **Multi-currency support.** Add currency columns and conversion rules if non-CAD spending becomes common.
- **Structured observability.** Add metrics and dashboards if structured `slog` logs and `/live` stop being enough.
