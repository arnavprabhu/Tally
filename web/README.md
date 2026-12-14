# Tally web

The Next.js 16 app behind the dashboard: the UI, the agent HTTP API, the installer
(`/install.sh`) and the agent downloads. It is a single-user app with no sign-in: every
request acts as the owner named by `TALLY_OWNER_EMAIL`, who is created on first run.

Setup, environment variables and architecture are in the [root README](../README.md); the
API and schema contract is in [SPEC.md](../SPEC.md).

```sh
cp .env.example .env.local                 # DATABASE_URL, TALLY_OWNER_EMAIL, NEXT_PUBLIC_APP_URL, CRON_SECRET
pnpm install
pnpm db:migrate                            # create or update the schema
pnpm dev                                   # http://localhost:3000
pnpm typecheck && pnpm lint && pnpm build
pnpm db:generate && pnpm db:migrate        # after editing src/db/schema.ts
```

It needs a Postgres 15+ database you run yourself; `DATABASE_URL` points at it.

Before `pnpm build`, run `pnpm build:agent` if you want `/install.sh` and the agent
downloads to work: it compiles the Go agent into `public/downloads/` with
`scripts/build-agent.sh`.

Scripts (the middle two rewrite data in place and accept `--dry-run`):

```sh
node scripts/seed-demo.mjs you@example.com # fill the dashboard with ~30 days of demo data
pnpm db:normalize-models                   # rewrite historical model names via src/lib/model-name.mjs
pnpm db:backfill-pricing                   # reprice zero-cost rows that have tokens and a known price
pnpm db:restore /path/to/dump              # load a JSON table dump (schema first; existing rows are kept)
```

Tests: `pnpm dlx tsx --test scripts/test-server.mts` (add `TALLY_DB_TESTS=1` to include
the database integration test, which creates and deletes a throwaway user).

`src/lib/server/session.ts` is the whole auth layer: it looks up the single owner row and
caches it per process. `src/lib/model-name.mjs` canonicalises model names on ingest.
