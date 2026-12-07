# Tally web

The Next.js 16 app behind the dashboard: the UI, the agent HTTP API, the installer
(`/install.sh`) and the agent downloads. In production it runs on `tally-server` as the
systemd user unit `tally-web` on `127.0.0.1:3000`, published by `tailscale serve` at
https://tally.example.com. There is no sign-in: every request acts as the owner
named by `TALLY_OWNER_EMAIL` (default `owner@example.com`).

Setup, environment variables and architecture are in the [root README](../README.md); the
API and schema contract is in [SPEC.md](../SPEC.md).

```sh
pnpm install
pnpm dev                                   # http://localhost:3000
pnpm typecheck && pnpm lint && pnpm build
pnpm db:generate && pnpm db:migrate        # after editing src/db/schema.ts
```

Local development needs Postgres. Either run one locally or tunnel to the host with
`ssh -L 5432:127.0.0.1:5432 tally-server` and set `DATABASE_URL` to it.

Maintenance scripts (they rewrite data in place; the last two accept `--dry-run`):

```sh
pnpm db:restore            # load web/.local-backup/neon-dump (needs db:migrate first; keeps existing rows)
pnpm db:normalize-models   # rewrite historical model names via src/lib/model-name.mjs
pnpm db:backfill-pricing   # reprice zero-cost rows that have tokens and a known price
```

Before `pnpm build`, run `pnpm build:agent` if you want `/install.sh` and the agent
downloads to work: it compiles the Go agent into `public/downloads/` with
`scripts/build-agent.sh`.

`src/lib/server/session.ts` is the whole auth layer: it looks up the single owner row and
caches it per process. `src/lib/model-name.mjs` canonicalises model names on ingest.
