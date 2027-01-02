---
status: accepted
---

# Single bearer API key for `/v1` and Authelia-protected read-only dashboard

Voltr Finance serves one personal and household deployment on Nautilus behind Traefik. Instead of building multi-user authentication, sessions, and key management early, the two interfaces use separate hostnames and trust boundaries backed by the same container:

- **`finance-api.nautilus.voltr.org/v1`.** Protected by one configured bearer key (`VOLTR_API_KEY`), compared with `crypto/subtle.ConstantTimeCompare`. The key authenticates the client installation, not a finance user. Actor and owner IDs remain explicit operation inputs.
- **`finance.nautilus.voltr.org`.** Protected by Traefik's `authelia@file` middleware (moved from BasicAuth to Authelia). The dashboard is read-only. Traefik excludes `/v1` and `/live` from the UI router so API paths cannot bypass bearer auth and UI paths never appear on the API hostname.

## Consequences

- The server needs no user passwords, session tables, key rotation UI, or CSRF machinery today.
- Anyone with the API key has full `/v1` read and write access. Keep the key out of git, require HTTPS, and isolate it in Voltio's sandbox credential store.
- Authelia grants installation-wide read access to the dashboard and does not select or authorize a finance user. `userId` and `householdId` remain bookmarkable query parameters.
- Browser writes remain disabled until application authentication, per-owner authorization, durable audit identity, and CSRF protection exist.
- Guardrails for Voltio, such as asking before moving protected budget lines, live in Voltio's own instructions rather than in Voltr's API key.

## Considered options

- **Multiple persisted, scoped API keys.** Improves attribution and least-privilege limits for Voltio, but adds key management and authorization scope that a single-owner homelab does not need yet.
- **Allow browser writes behind Authelia or BasicAuth.** Convenient for quick edits, but lacks per-user audit identity and CSRF protection.
- **Serve `/v1` and `/` on one hostname.** Risks proxy middleware conflicts between Authelia redirects and bearer-authenticated CLI requests.
