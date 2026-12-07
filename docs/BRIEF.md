# Tally — shared brief for all build workers

> **Historical.** Written at the start of the build (October 2026), when Tally was a hosted
> multi-user app. It is now a private single-user install on `tally-server` (Tailscale-only,
> local Postgres 18, no sign-in). See [README](../README.md) and [SPEC](../SPEC.md) for the
> current state; the contracts, paths and ground rules below still apply.

Project root: /Users/me/Desktop/Projects/Tally  (git repo, GitHub arnavprabhu/Tally, private)
READ FIRST: /Users/me/Desktop/Projects/Tally/SPEC.md — the full product spec and contracts.
Contracts (do NOT edit; if you truly need a change, write it in your final report instead):
  - web/src/db/schema.ts (Drizzle schema; run migrations against your local Postgres)
  - web/src/db/index.ts, web/src/lib/server/session.ts (single-user owner lookup)
  - agent/internal/core/provider.go, agent/internal/core/util.go
Reference implementation (read-only): references/CodexBar (Swift macOS app by steipete that tracks ~130 AI providers).
  - Per-provider code: references/CodexBar/Sources/CodexBarCore/Providers/<Name>/
  - Per-provider docs:  references/CodexBar/docs/<name>.md  (plus docs/features, docs/cli.md, docs/architecture.md)
  - Shared cost scanning (Claude/Codex logs, pricing): references/CodexBar/Sources/CodexBarCore/CostUsage*.swift, Vendored/, Config/

What Tally is: an AI usage & cost tracker. A Go agent (`tally`) runs as a background daemon on each macOS/Linux
machine, reads local AI tool logs / calls provider usage APIs with credentials that stay on the machine, aggregates into
hourly buckets, and uploads ONLY numbers (tokens, cost, limits, model, project basename, account label) to a Next.js
app (self-hosted on `tally-server`: Postgres 18 + single-user owner account, no sign-in).

Ground rules for every worker
- Stay inside the files/dirs you OWN (listed in your task). Other workers are editing the rest of the repo at the same
  time. Never reformat, move or delete files you don't own.
- Do NOT run any git command that changes state (no add/commit/stash/checkout/reset/push). The lead commits.
- Do NOT deploy anywhere, do NOT touch external cloud services or env vars, do NOT run DB migrations.
- Privacy: never send/print/log prompts, code, completions, secrets, tokens, or full file paths. When validating
  against the real files on this Mac (~/.claude, ~/.codex, etc.) do it read-only and only print aggregate numbers.
- macOS Keychain: never run anything that can pop a Keychain dialog (no `security find-generic-password` during your
  testing). Browser cookie extraction is out of scope.
- Go: module github.com/arnavprabhu/tally/agent, Go 1.27, CGO_ENABLED=0, stdlib only plus modernc.org/sqlite (already in
  go.mod) — do not add other modules. Build/test only YOUR packages (`go build ./internal/providers/foo/...`,
  `go test ./internal/providers/foo/...`) since other packages may be mid-edit. gofmt your files.
- Web: pnpm, Next.js 16 App Router (read web/node_modules/next/dist/docs/ for anything you're unsure about — APIs
  changed vs. older Next; e.g. middleware is now `proxy.ts`, request APIs like cookies()/headers()/params are async),
  React 19, Tailwind v4, TypeScript strict. Dependencies already installed: drizzle-orm,
  pg, zod, web-push, resend, drizzle-kit, dotenv. Avoid adding more unless essential.
  web/.env.local has a working local DATABASE_URL and secrets; do not print it.
- The user prefers speed: build everything, compile/typecheck cleanly, add focused unit tests with fixtures; the lead
  runs the end-to-end test at the end.
- Final answer: a SHORT report — files created, what works, what's stubbed/skipped and why, any contract change you
  need, and exact commands to build/test your part.
