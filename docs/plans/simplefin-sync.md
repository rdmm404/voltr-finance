# Plan: automatic bank sync (SimpleFIN)

Not built. Transactions are currently entered by hand, mostly by Voltio from bank screenshots. SimpleFIN Bridge (about $15/year, read-only, backed by MX) can sync Canadian bank transactions automatically.

## What it adds

- **SimpleFIN adapter (`internal/simplefin`).** Claim a setup token once, then poll `GET {access_url}/accounts?version=2` using `SIMPLEFIN_ACCESS_URL`.
- **Bank-sync application feature (`internal/app/banksync`).** Define an application-owned `Provider` port with these behaviors:
  - Upsert transactions idempotently by `simplefin:<account_id>:<txn_id>`. The old content hash was already removed in the transaction modernization.
  - Keep a fallback match on account, amount, date, and description because SimpleFIN Bridge has re-issued transaction IDs before (`bridge-issues #28`).
  - Map each bank account to the Voltr account, author, and household that own it.
  - Store raw transaction JSON, `category_source`, and any predicted category so labeled data builds up for a future categorizer.
  - Optionally write `account_reading` rows with an import source so bank balances stay fresh.
- **Polling and manual trigger.** Poll once or twice a day from a ticker in `cmd/api`, re-reading a 30 to 60 day window each run to catch late-posting transactions. Add a `sync` CLI command and `/v1` endpoint for manual runs.
- **Pending totals.** Scotiabank (via MX) does not list itemized pending transactions even with `pending=1`, but `available-balance` subtracts them. Show the pending total per account as `balance - available-balance`. Check credit card sign semantics against the Scotiabank app first, and note that holds and deposits also affect this difference.
- **Error reporting.** Show SimpleFIN `errlist` errors. For example, `con.auth` means the bank connection must be re-authenticated in the Bridge.

## Follow-up: itemized pending transactions

Parse Scotiabank purchase alerts from push notifications or email to record itemized pending transactions. Match each pending entry to its posted SimpleFIN transaction (by account, amount, date within a few days, and merchant) and replace it when the posted transaction arrives.

## Security

- `SIMPLEFIN_ACCESS_URL` embeds credentials with read access to every linked account. Keep it out of git and logs, and redact the userinfo component before any logging.
- Prefer bank connections that redirect to the bank for token-based approval over connections that store bank passwords with MX.

## Open questions

- Verify SimpleFIN Bridge coverage and payload quality for my Canadian banks first. Check whether they populate `payee` or useful fields in `extra`.
- Resolved: `transaction.amount` is already `NUMERIC(12,2)` and the old content hash has been removed, so no pre-sync schema migration is needed for amounts or hashes.

## References

- SimpleFIN protocol: https://www.simplefin.org/protocol.html
- Reference implementation: https://github.com/securo-finance/securo/blob/main/backend/app/providers/simplefin.py

This plan is done when `cmd/api` syncs posted bank transactions idempotently on a schedule, maps them to Voltr accounts, and reports connection errors without duplicating manual entries.
