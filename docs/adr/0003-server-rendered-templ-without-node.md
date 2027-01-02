---
status: accepted
---

# Server-rendered templ dashboard with standalone Tailwind and no Node runtime

The human dashboard (`internal/webui`) runs as an inbound adapter inside the Go server. It uses `templ` components and a version- and SHA-256-pinned standalone Tailwind CSS executable (`scripts/install-tailwind.sh`). Static assets (minified CSS and Latin-subset JetBrains Mono fonts) embed into the binary with `//go:embed` and serve from `/assets/` with no third-party requests.

Interactivity relies on standard HTML: GET forms and URL query parameters (`month`, `userId`, `householdId`, `tab`), `<details>` and `<summary>` for transaction lists and warning drawers, and a server-rendered percentage-coordinate SVG for the 6-week chequing projection chart. The build uses no JavaScript framework, bundler, or Node runtime.

## Consequences

- One Go binary serves both `/v1` and `/`, with no sidecar service, internal HTTP hop, or browser API credential problem.
- Generated `*_templ.go` files stay committed so `go test` and `go build` work without extra code generation. CI verifies that `go tool templ generate` leaves no diff and that Tailwind builds `app.css` reproducibly.
- Go view models (`internal/webui/viewmodels.go`) compute all formatting and semantic states, keeping templates free of arithmetic and easy to test.
- Eagerly rendering monthly transaction details increases HTML size slightly, which is acceptable for a private monthly dashboard.
- If a later feature needs client-side scripting (such as forecast what-if sliders), native ES modules can be added without a bundler, or npm and esbuild introduced only when needed.

## Considered options

- **Single-page app (React, Vite, or Next.js) calling `/v1`.** Adds Node, a build pipeline, a second runtime or static host, and browser-side auth handling for a read-only view.
- **External static HTML generator script.** The previous script duplicated budget-report mapping logic outside Go, risked inconsistent snapshots across multiple CLI calls, and required manual regeneration.
- **HTMX for partial updates.** Unnecessary while full-page GET navigation, `<details>`, and URL tabs cover every interaction.
