## Why

Transactions are entered by hand today. SimpleFIN Bridge (about $15/year, read-only, backed by MX) can sync Canadian bank transactions automatically, so voltr-finance should pull them in.

## What Changes

- Add a SimpleFIN adapter (`internal/simplefin`): claim a setup token once, then `GET {access_url}/accounts?version=2`. Configured with `SIMPLEFIN_ACCESS_URL`.
- Add a bank-sync use case (`internal/app/banksync`) behind an application-owned `Provider` port. It upserts transactions idempotently by `simplefin:<account_id>:<txn_id>`, not by the content hash, so identical same-day purchases don't collide. Keep a fallback match on account, amount, date and description, because the Bridge has re-issued transaction IDs before (bridge-issues #28).
- Poll once or twice a day and re-read a 30–60 day window each time, because the Bridge exposes late transactions. Run it from a ticker in `cmd/api`, plus a `sync` CLI command and endpoint for manual runs.
- Scotiabank (via MX) doesn't list pending transactions, even with `pending=1`, but `available-balance` already subtracts them. Show the pending total for each account as `balance - available-balance`. For credit cards, check the sign and meaning against the Scotia app first. Holds and deposits also affect this number.
- Follow-up: get itemized pending transactions by parsing Scotia purchase alerts (push or email). Match each to SimpleFIN's posted transaction (account, amount, date within a few days, merchant) and replace it when it arrives.
- Map bank accounts to the author and household that own them.
- Store raw transaction JSON. Record `category_source` and the predicted category, so labels exist for a future System 1 categorizer.
- Surface `errlist` errors (`con.auth` means re-login in the Bridge).

## Open Questions

- Check Bridge coverage and data quality for my banks first. Do they send `payee` or anything useful in `extra`?
- Switch `amount` from `real` to `numeric` or integer cents before syncing a lot of data?

## Security

- The access URL has credentials embedded and allows reading every linked account. Keep it out of git and logs, and redact the userinfo part before logging.
- Prefer banks whose connection redirects to the bank to approve (token-based) over banks that need my password stored with MX.

## References

- Protocol: https://www.simplefin.org/protocol.html
- Reference implementation: https://github.com/securo-finance/securo/blob/main/backend/app/providers/simplefin.py
