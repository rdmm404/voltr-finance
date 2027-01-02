# Architecture: the REST API

The versioned JSON API lives under `/v1`. Handlers live in `internal/httpapi/*` and share wire contracts in `internal/api`. The server uses Go's standard `net/http` router and `encoding/json` with unknown-field rejection, with no web framework.

## Authentication and error format

- **Bearer authentication.** Every `/v1` route requires `Authorization: Bearer <VOLTR_API_KEY>`. `internal/httpapi/auth.go` compares keys with `crypto/subtle.ConstantTimeCompare`. Missing or invalid credentials return `401` with `WWW-Authenticate: Bearer`, and the server never logs credentials. The key authenticates the client installation, not a finance user ([ADR 0002](../adr/0002-single-bearer-key-and-authelia-ui.md)).
- **Liveness.** `GET /live` requires no authentication and is only for container-local health checks.
- **Error envelope.** Every request-level error returns this JSON structure:

```json
{"error":{"code":"validation_error","message":"safe message"}}
```

Handlers map application error kinds (`internal/app/errors`) to HTTP status codes:

- Malformed JSON or validation error returns `400`.
- Missing or invalid API key returns `401`.
- Missing resource returns `404`.
- Conflict or invariant violation returns `409`.
- Unexpected internal error returns `500`. The server logs internal details with `slog` and never returns them to the caller.

Collection endpoints always serialize as JSON arrays (`[]`, never `null`).

## Routes

All route constants live in `internal/api/routes.go`.

### Transactions

- `POST /v1/transactions` creates one transaction and returns `201`.
- `POST /v1/transactions/bulk` creates a batch with per-item partial success and returns `200`.
- `GET /v1/transactions` lists transactions with optional filters (`ids`, `authorId`, `householdId`, `account`, `fromDate`, `toDate`, `search`, `includeDeleted`, `onlyDeleted`, `sort`, `order`, `limit`, `offset`).
- `GET /v1/transactions/{id}` gets one transaction by ID.
- `PATCH /v1/transactions/{id}` applies a partial update to one transaction.
- `PATCH /v1/transactions/bulk` updates a batch with per-item partial success and returns `200`.
- `DELETE /v1/transactions` soft-deletes a batch of IDs supplied with audit fields in the JSON body.
- `POST /v1/transactions/restore` restores a batch of soft-deleted transaction IDs.

Transaction rules:

- Amounts are exact decimal strings backed by `NUMERIC(12,2)` with up to two decimal places and cannot be zero. Positive values are expenses; negative values are credits or refunds.
- Dates accept either `on` (`YYYY-MM-DD`, stored at noon `America/Toronto`) or `at` (`RFC3339` exact instant), never both.
- Nullable PATCH fields use explicit JSON `null` to clear a field and omit the field to leave it unchanged (`internal/app/patch`).
- There is no content-hash deduplication column (`transaction_id` was dropped).
- `householdId` is optional. Omit it for a personal transaction, or set it for a household transaction.
- `account` (name or ID) is required on days after the author's chequing or card opening date, and rejected on days before that opening date.
- `budgetMonth` (`YYYY-MM`, within one year of the transaction date) overrides which budget month counts the transaction without changing its date.
- Bulk endpoints (`create`, `update`, `delete`, `restore`) return `200` for any syntactically valid envelope with `succeeded` and `failed` arrays ordered by input `index`.

### Users, households, and categories

- **Users.** `POST /v1/users`, `GET /v1/users`, `GET /v1/users/{id}`, `PATCH /v1/users/{id}`, and `POST /v1/users/resolve` (by `userId` or `name`).
- **Households.** `GET /v1/households`, `GET /v1/households/{id}`, `GET /v1/households/{id}/users`, and `GET /v1/households/resolve` (by `name`).
- **Categories.** `POST /v1/categories`, `GET /v1/categories`, `GET /v1/categories/{code}`, `PATCH /v1/categories/{code}`, and `DELETE /v1/categories/{code}` (soft deactivation).

### Monthly budgets

- `GET /v1/budgets/monthly` reads a budget by owner (`userId` or `householdId`) and `year` and `month`. It returns `404` when no budget exists.
- `POST /v1/budgets/monthly` idempotently ensures a monthly budget exists. When creating a new month, it copies manual lines and category mappings from the latest earlier budget for that owner. It returns `201` if it created the budget and `200` if the budget already existed.
- `GET /v1/budgets/{id}/report` returns the monthly report inside a read-only PostgreSQL transaction with repeatable-read isolation. The response includes manual lines, recurring bills attached by category without altering manual caps, standalone `billCategories`, unmapped manual transactions, and separate manual, bills, and combined totals.
- `POST /v1/budgets/{id}/lines`, `PATCH /v1/budget-lines/{id}`, and `DELETE /v1/budget-lines/{id}` manage manual budget lines. Optional `reason` and `by` fields record attribution (`by` defaults to `api`).
- `POST /v1/budgets/{id}/moves` transfers allocation between two lines in the same budget without changing the total or dropping a line below its actual spending.
- `GET /v1/budgets/{id}/changes` returns immutable budget change history, newest first.

### Cash

All `/v1/cash` resource routes are ID-based endpoints in `internal/httpapi/cash`:

- **Position and settings.** `GET /v1/cash/position`, `GET` and `PATCH /v1/cash/settings`, and `POST /v1/cash/checkpoints`.
- **Accounts and checks.** `GET` and `POST /v1/cash/accounts`, `PATCH /v1/cash/accounts/{id}`, `POST /v1/cash/accounts/{id}/close`, `POST /v1/cash/accounts/{id}/accept`, `GET /v1/cash/accounts/{id}/history`, and `POST /v1/cash/account-checks`.
- **Transfers.** `GET` and `POST /v1/cash/transfers`, and `DELETE /v1/cash/transfers/{id}`.
- **Pay.** `GET` and `POST /v1/cash/pay-sources`, `PATCH /v1/cash/pay-sources/{id}`, `POST /v1/cash/pay-sources/{id}/end`, `GET` and `PUT /v1/cash/pay-sources/{id}/payroll`, `PUT /v1/cash/pay-sources/{id}/schedule`, `GET /v1/cash/pays`, and `POST /v1/cash/pay-sources/{id}/pays/{date}/{receive,undo,waiting}`.
- **Recurring bills and planned costs.** `GET /v1/cash/recurring`, `GET /v1/cash/recurring/suggestions`, `GET` and `POST /v1/cash/costs`, `PATCH /v1/cash/costs/{id}`, `POST /v1/cash/costs/{id}/end`, `GET /v1/cash/costs/upcoming`, and `POST /v1/cash/costs/{id}/occurrences/{date}/{skip,change,link,unlink,undo}`.
