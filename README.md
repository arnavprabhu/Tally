# Tally

**Every token. Every dollar. Every machine.**

Tally tracks how much you use AI coding tools and what it costs, across all of your
machines and accounts, in one dashboard. A small agent runs on each machine. It reads the
usage logs and quota APIs your tools already have, and uploads only hourly totals.

Tally is self-hosted on **tally-server** (Ubuntu 26.04) and reachable only over Tailscale at
**https://tally.example.com**. It is a single-user install with no sign-in: every
request is the owner account named by `TALLY_OWNER_EMAIL` (default
`owner@example.com`), so the dashboard opens straight away.

```sh
curl -fsSL https://tally.example.com/install.sh | sh
tally login
```

The first command installs the agent and its background service. The second links this
machine to the install through a device-code flow: it shows a code, you approve it at
`/device` in the browser, and syncing starts a few seconds later. The agent updates itself
once a day after that.

---

## What you get

| | |
|---|---|
| **Tokens** | Input, output, cache read and write, and reasoning tokens, per hour, model, project and machine |
| **API-equivalent value** | What your usage would cost at public list prices, from a versioned pricing table |
| **Real spend** | Subscriptions prorated per day, plus API dollars you were actually billed |
| **Value multiplier** | API value divided by real spend: how much your subscriptions are worth to you |
| **Plan limits** | Live quota windows with reset countdowns (Claude 5-hour and weekly, Codex, Cursor, SuperGrok, Copilot, …) |
| **Alerts** | Spend and limit thresholds by email and web push |
| **Exports** | CSV of everything you have uploaded |

The dashboard can show today, 7 days, 30 days, this month, all time or a custom range. The
chart can show API value, real spend or tokens, split by provider, with hover details.
There are breakdowns by provider, account, model, project and machine.

## Supported tools

**111 sources — providers and harnesses.** The agent detects them automatically. Nothing is enabled unless it is
found on the machine or you give it a key.

- **Local logs** (token-level usage, no key needed): Claude Code, Codex, Gemini CLI,
  GitHub Copilot CLI, Grok CLI, Hermes Agent, OpenCode (harness), Kilo, Factory Droid,
  Pi, Muse Code, UraionCode, JetBrains AI.
- **Plan and quota APIs** (from your existing login): Claude, ChatGPT/Codex, Cursor,
  SuperGrok, Copilot, Antigravity, Augment, Kiro, ClinePass, OpenCode Go (provider),
  Hugging Face and more.
- **Billing APIs** (with a key, which stays on the machine): OpenAI, Anthropic (Claude
  Platform), OpenRouter, AWS Bedrock, Azure OpenAI, Mistral, DeepSeek, Groq, Fireworks,
  DeepInfra, and dozens of gateways and resellers.

Run `tally providers` for the full list with what was detected on your machine. Per-provider
notes live in [`agent/docs/providers/`](agent/docs/providers).

## Privacy

Only numbers and a few labels leave your machine:

| Uploaded | Never uploaded |
|---|---|
| token and request counts, cost (USD) | prompts, completions |
| model name, hour bucket | source code, file paths |
| project **folder name** (basename only) | API keys, OAuth tokens, cookies |
| hostname, plan-limit %, account label | anything else in your logs |

Account ids are hashed before upload. You can inspect every byte with
`tally sync --dry-run`. Keys for billing APIs are stored locally in
`~/.config/tally/config.json` (mode 0600). See https://tally.example.com/privacy.

---

## How it works

```
 your machines                                    tally-server (Tailscale)
┌───────────────────────────────┐                ┌─────────────────────────────────┐
│ tally daemon (launchd/systemd)│  hourly totals │ Next.js 16 · single-user        │
│  ├ reads local tool logs      │ ─────────────▶ │ /api/ingest → local Postgres 18 │
│  ├ polls quota/billing APIs   │  device token  │ dashboard · alerts · CSV export │
│  └ dedupes, buckets by hour   │                │ daily job (cleanup, summaries)  │
└───────────────────────────────┘                └─────────────────────────────────┘
```

- **Agent** (`agent/`, Go, a single static binary for macOS and Linux). The daemon syncs
  hourly, a couple of minutes past the hour on every machine, so the database wakes once
  an hour for the whole fleet. Uploads are idempotent absolute totals per
  (machine, provider, account, model, project, hour), so retries and several machines
  never double count.
- **Web** (`web/`, Next.js 16 App Router with TypeScript and Tailwind v4, Drizzle + `pg` on
  Postgres 18). It runs on `tally-server` as the systemd user unit `tally-web` on
  `127.0.0.1:3000`, published by `tailscale serve`; Postgres listens on localhost only.
  Single-user owner account with no sign-in. Machines link through a device-code flow, and
  the server stores only the hash of each device token.
- **[`SPEC.md`](SPEC.md)** is the contract between the two: the schema, the HTTP API, the
  privacy rules and the agent CLI.

## The agent

```
tally login [--server URL]          link this machine (browser device-code flow)
tally status                        account, service, last sync, updates, providers
tally sync [--dry-run] [--full]     collect + upload once (dry-run prints the payload)
tally providers [enable|disable id] list / toggle providers
tally keys set|rm|ls <id>           store API keys locally (hidden prompt)
tally service install|uninstall|status
tally update [--check] [--force]
tally logout · tally version · tally licenses
```

**Background service.** The installer sets it up for you (an interactive install asks
first; `TALLY_YES=1` skips the question, `TALLY_SKIP_SERVICE=1` skips the service):

- **macOS:** a launchd LaunchAgent.
- **Linux:** a systemd user unit. Lingering is turned on when allowed, so it also runs at
  boot. Root gets a system unit instead. Containers and hosts without systemd get an
  `@reboot` cron entry.
- **Before login:** the service starts right away. It waits until you run `tally login`,
  then picks up the change within seconds. It also restarts on its own if it crashes.

**Updates.** Once a day the daemon checks the published release manifest. It only accepts a
manifest signed with the maintainer's offline release key (the public key is built into the
agent), then downloads the new binary, checks its SHA-256 against the signed manifest and
swaps it in place. No downloaded script is ever run, so a compromised server can't push code
to installed agents. To turn updates off, set `TALLY_AUTO_UPDATE=0` or put
`"auto_update": false` in `config.json`. To update right away, run `tally update`.

**Installer options** (environment variables):

- `TALLY_INSTALL_DIR`: where to put the binary (default `~/.local/bin`).
- `TALLY_SKIP_SERVICE=1`: install the binary only.
- `TALLY_SERVER`: use a self-hosted server.
- `TALLY_QUIET=1`: print less.

The installer refuses to run through `sudo`, because Tally is a per-user install.

## Development

**Requirements:** Go 1.27+, Node 20+, pnpm 9, and Postgres 15+ (the host runs 18).

In production the database lives on `tally-server` and listens on localhost only. To use it
from the Mac, keep a tunnel open in another terminal and point `DATABASE_URL` at it:

```sh
ssh -L 5432:127.0.0.1:5432 tally-server
# DATABASE_URL=postgresql://localhost:5432/tally
```

Or run a throwaway local Postgres (Homebrew `postgresql@18`, Postgres.app, Docker) and
`createdb tally`.

```sh
# one-time database setup, for a local Postgres
createdb tally

# agent
cd agent
make build            # → bin/tally (version from agent/VERSION)
make test             # go test ./...
go run ./cmd/tally sync --dry-run

# web
cd web
cp .env.example .env.local   # set DATABASE_URL and CRON_SECRET (openssl rand -base64 32)
pnpm install
pnpm db:migrate       # creates the schema from drizzle/
pnpm db:restore       # optional: load the old hosted DB dump from .local-backup/neon-dump
pnpm build:agent      # optional: tarballs + installer under public/downloads
pnpm dev              # http://localhost:3000
pnpm typecheck && pnpm lint && pnpm build
pnpm db:generate      # after editing src/db/schema.ts → drizzle/*.sql
```

`pnpm db:normalize-models` and `pnpm db:backfill-pricing` rewrite historical rows; both
have dry runs (`node scripts/normalize-models.mjs --dry-run`,
`node scripts/backfill-pricing.mjs --dry-run`). See [Models and pricing](#models-and-pricing).

**Web environment** (`web/.env.local`; see SPEC.md for details).

- Database and owner: `DATABASE_URL`, `NEXT_PUBLIC_APP_URL` (in production
  `https://tally.example.com`; `/install.sh` reads it), `TALLY_OWNER_EMAIL`
  (default `owner@example.com`; that row must exist in `user`).
- Email and push: `RESEND_API_KEY`, `EMAIL_FROM`, `NEXT_PUBLIC_VAPID_PUBLIC_KEY`,
  `VAPID_PRIVATE_KEY`, `VAPID_SUBJECT`.
- Cron and agent tuning: `CRON_SECRET`, plus the optional `TALLY_SYNC_INTERVAL_SECONDS`
  and `TALLY_MIN_AGENT_VERSION`.

Without Resend, emails are printed to the server console instead of being sent. There is
no sign-in: open `/dashboard` directly.

The daily housekeeping endpoint runs at `GET /api/cron/daily` and needs
`Authorization: Bearer $CRON_SECRET`. Alerts themselves are evaluated on every ingest;
a local cron/launchd job only needs to call the daily endpoint once a day.

### Models and pricing

Model names are canonicalised on ingest by `web/src/lib/model-name.mjs` so one model from
different routers or local builds is one row. It strips router prefixes (`cline-pass/`,
`deepseek/`, `nvidia-`, `vmc/`, `cw-`), deployment tags (`-1017`), fallback aliases, the
`-contributor` access tag, role and
release tags (`-trial`, `-preview`, `-control`, `-build`, `-thinking`), reasoning-effort
suffixes (`-xhigh/-high/-medium/-low`), context tags (`[1m]`, `-900k`) and `:free`; folds
local quantisation and build tags (`Q4_K_XL`, `oQ6e`, `MLX-4bit`, `nvfp4`, `GSQ-RCO`,
`Sushi`, `REAP`, `splash`, `coder`, `pi-adapted`) onto the base model; and resolves local
aliases (`qwen35b`, `lfm2.5-24b-a2b`, the Nemotron sizes, the ornith base, swift builds).
The database currently holds 89 distinct model names.

Pricing is the LiteLLM table plus CodexBar fallbacks, refreshed with
`agent/scripts/update-pricing.sh` (or `make pricing` in `agent/`), which writes
`agent/internal/pricing/pricing.json` and copies it to `web/public/pricing.json` for
`GET /api/pricing`. Current version `2026.12.12-da11d381`, 3,806 models. Agents embed that
table as their starting point and then keep it current themselves: every sync checks the
LiteLLM price list (a conditional request, at most once an hour), rebuilds the table with
the same code the generator uses and saves it as `pricing-live.json` in the state dir. No
rebuild or reinstall is needed for a price change or a new model. `tally status` shows
the table in use and when it was last checked; `TALLY_LIVE_PRICING=0` or
`"live_pricing": false` in `config.json` turns the refresh off. Historical rows with
`cost_usd = 0`, tokens and a known price can be repriced with `pnpm db:backfill-pricing`
— only those rows are touched.

Prices are dated: the table keeps every superseded price in `history` with the time it
stopped applying, and usage is always priced at the rate in effect when it happened. A
price change therefore only affects new usage; re-syncing old usage (`tally sync --full`,
a reinstall, another machine) reproduces the cost it already has. See SPEC.md § Pricing.

### Versioning and releases

The agent uses semantic versioning. [`agent/VERSION`](agent/VERSION) is the single source
of truth.

- Enable the repo hooks once per clone with `git config core.hooksPath .githooks`. After
  that, any commit that changes shipped agent code bumps the **patch** version and signs
  the release (`scripts/sign-release.sh`): it builds the staged agent for every platform
  and signs the binaries' hashes into `agent/release/release.txt{,.sig}` with the key at
  `~/.config/tally-release/signing.key`. That key never leaves the maintainer's machine —
  back it up. `TALLY_NO_RELEASE=1 git commit …` commits agent code without releasing it.
- Bump by hand for bigger releases: `scripts/bump-version.sh minor` or
  `scripts/bump-version.sh major`.
- Build and run everything locally: `pnpm build:agent` (reproducibly cross-compiles the
  agent for darwin and linux on amd64 and arm64 with a pinned, checksum-verified Go
  toolchain) publishes the tarballs, `checksums.txt` and `version.txt` under
  `web/public/downloads/`; `pnpm build && pnpm start` serves them. It publishes
  `release.txt{,.sig}` only if its binaries match the signed manifest byte for byte.
- Installed agents pick up a signed release within a day; unsigned builds are never
  pushed to them.

### Repo layout

```
agent/          Go agent: cmd/tally, internal/{cli,runtime,providers,service,upload,pricing,…}
  docs/         per-provider integration notes
  VERSION       agent release version
web/            Next.js app: src/app (pages + /api), src/db (Drizzle schema), drizzle/ (migrations)
  src/lib/server/  owner lookup (session.ts), ingest, alerts, push
  src/lib/model-name.mjs  model canonicalisation used on ingest
  scripts/      restore-dump.mjs, normalize-models.mjs, backfill-pricing.mjs, build-agent.sh
scripts/        repo tooling (version bump, release signing)
.githooks/      pre-commit (agent version bump + release signing)
SPEC.md         shared contract between agent and web
references/     read-only reference material (not deployed)
```

## Security

- **Device tokens:** minted when the agent finishes the device-code flow and stored only as
  a SHA-256 hash.
- **OAuth tokens:** encrypted at rest.
- **Web hardening:** security headers on every response (including CSP
  `frame-ancestors 'none'`), shared Postgres-backed rate limits, and push endpoints
  restricted to known push services.
- **Installs:** the installer checks the tarball against `checksums.txt`.
- **Updates:** agents only install releases signed with an offline ed25519 key, verified
  against the public key compiled into the agent, and only talk to an https server
  (plain http is allowed for localhost only).

Please report vulnerabilities to security@example.com.

## Legal

[Privacy](https://tally.example.com/privacy) ·
[Terms](https://tally.example.com/terms) ·
[Cookies](https://tally.example.com/cookies) ·
[Open-source notices](https://tally.example.com/open-source) (also `tally licenses`)

© Arnav Prabhu. All rights reserved.
