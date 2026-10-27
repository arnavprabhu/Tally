# Tally web

The Next.js 16 app behind https://tally.example.com: the dashboard, the agent HTTP API,
the installer (`/install.sh`) and agent downloads. Setup, environment variables and
architecture are in the [root README](../README.md); the API and schema contract is in
[SPEC.md](../SPEC.md).

```sh
pnpm install
pnpm dev                                   # http://localhost:3000
pnpm typecheck && pnpm lint && pnpm build
pnpm db:generate && pnpm db:migrate        # after editing src/db/schema.ts
```

Vercel runs `pnpm vercel-build`. It compiles the Go agent into `public/downloads/` with
`scripts/build-agent.sh`, then runs `next build`.
