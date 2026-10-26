# Tally — shared brief for all build workers

Project root: /Users/me/Desktop/Projects/Tally  (git repo, GitHub arnavprabhu/Tally, private)
READ FIRST: /Users/me/Desktop/Projects/Tally/SPEC.md — the full product spec and contracts.
Contracts (do NOT edit; if you truly need a change, write it in your final report instead):
  - web/src/db/schema.ts (Drizzle schema, already migrated to Neon)
  - web/src/db/index.ts, web/src/lib/auth.ts (Better Auth config)
  - agent/internal/core/provider.go, agent/internal/core/util.go
Reference implementation (read-only): references/CodexBar (Swift macOS app by steipete that tracks ~130 AI providers).
  - Per-provider code: references/CodexBar/Sources/CodexBarCore/Providers/<Name>/
  - Per-provider docs:  references/CodexBar/docs/<name>.md  (plus docs/features, docs/cli.md, docs/architecture.md)
  - Shared cost scanning (Claude/Codex logs, pricing): references/CodexBar/Sources/CodexBarCore/CostUsage*.swift, Vendored/, Config/

What Tally is: an AI usage & cost tracker. A Go agent (`tally`) runs as a background daemon on each macOS/Linux
machine, reads local AI tool logs / calls provider usage APIs with credentials that stay on the machine, aggregates into
hourly buckets, and uploads ONLY numbers (tokens, cost, limits, model, project basename, account label) to a Next.js
app on Vercel (Neon Postgres + Better Auth with GitHub/Google). Public product, free at launch.

Ground rules for every worker
- Stay inside the files/dirs you OWN (listed in your task). Other workers are editing the rest of the repo at the same
  time. Never reformat, move or delete files you don't own.
- Do NOT run any git command that changes state (no add/commit/stash/checkout/reset/push). The lead commits.
- Do NOT deploy, do NOT touch Vercel/Neon settings or env vars, do NOT run DB migrations.
- Privacy: never send/print/log prompts, code, completions, secrets, tokens, or full file paths. When validating
  against the real files on this Mac (~/.claude, ~/.codex, etc.) do it read-only and only print aggregate numbers.
- macOS Keychain: never run anything that can pop a Keychain dialog (no `security find-generic-password` during your
  testing). Browser cookie extraction is out of scope.
- Go: module github.com/arnavprabhu/tally/agent, Go 1.27, CGO_ENABLED=0, stdlib only plus modernc.org/sqlite (already in
  go.mod) — do not add other modules. Build/test only YOUR packages (`go build ./internal/providers/foo/...`,
  `go test ./internal/providers/foo/...`) since other packages may be mid-edit. gofmt your files.
- Web: pnpm, Next.js 16 App Router (read web/node_modules/next/dist/docs/ for anything you're unsure about — APIs
  changed vs. older Next; e.g. middleware is now `proxy.ts`, request APIs like cookies()/headers()/params are async),
  React 19, Tailwind v4, TypeScript strict. Dependencies already installed: better-auth, drizzle-orm,
  @neondatabase/serverless, zod, web-push, resend, drizzle-kit, dotenv. Avoid adding more unless essential.
  web/.env.local has a working DATABASE_URL (real Neon dev DB) and secrets; do not print it.
- The user prefers speed: build everything, compile/typecheck cleanly, add focused unit tests with fixtures; the lead
  runs the end-to-end test at the end.
- Final answer: a SHORT report — files created, what works, what's stubbed/skipped and why, any contract change you
  need, and exact commands to build/test your part.
