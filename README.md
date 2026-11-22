# Tally

**Every token. Every dollar. Every machine.**

Tally tracks how much you use AI coding tools and what it costs, across all of your
machines and accounts, in one dashboard. A small agent runs on each machine. It reads the
usage logs and quota APIs your tools already have, and uploads only hourly totals.

Live at **https://tally.example.com**

```sh
curl -fsSL https://tally.example.com/install.sh | sh
tally login
```

The first command installs the agent and its background service. The second links the
machine to your account. Syncing starts a few seconds after you approve the machine in
your browser, and the agent updates itself once a day after that.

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

**111 providers.** The agent detects them automatically. Nothing is enabled unless it is
found on the machine or you give it a key.

- **Local logs** (token-level usage, no key needed): Claude Code, Codex, Gemini CLI,
  GitHub Copilot CLI, Grok CLI, Hermes Agent, OpenCode / OpenCode Go, Kilo, Factory Droid,
  Pi, Muse Code, UraionCode, JetBrains AI.
- **Plan and quota APIs** (from your existing login): Claude, ChatGPT/Codex, Cursor,
  SuperGrok, Copilot, Antigravity, Augment, Kiro, ClinePass, Hugging Face and more.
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
 your machines                                    tally.example.com (Vercel)
┌───────────────────────────────┐                ┌─────────────────────────────────┐
│ tally daemon (launchd/systemd)│  hourly totals │ Next.js 16 · Better Auth        │
│  ├ reads local tool logs      │ ─────────────▶ │ /api/ingest → Neon Postgres     │
│  ├ polls quota/billing APIs   │  device token  │ dashboard · alerts · CSV export │
│  └ dedupes, buckets by hour   │                │ daily cron (cleanup, summaries) │
└───────────────────────────────┘                └─────────────────────────────────┘
```

- **Agent** (`agent/`, Go, a single static binary for macOS and Linux). The daemon syncs
  hourly, a couple of minutes past the hour on every machine, so the database wakes once
  an hour for the whole fleet. Uploads are idempotent absolute totals per
  (machine, provider, account, model, project, hour), so retries and several machines
  never double count.
- **Web** (`web/`, Next.js 16 App Router with TypeScript and Tailwind v4, Drizzle on Neon
  Postgres, Better Auth with GitHub). Machines link through a device-code flow, and the
  server stores only the hash of each device token.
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

**Requirements:** Go 1.27+, Node 20+, pnpm 9.

```sh
# agent
cd agent
make build            # → bin/tally (version from agent/VERSION)
make test             # go test ./...
go run ./cmd/tally sync --dry-run

# web
cd web
pnpm install
pnpm dev              # http://localhost:3000
pnpm typecheck && pnpm lint && pnpm build
pnpm db:generate      # after editing src/db/schema.ts → drizzle/*.sql
pnpm db:migrate
```

**Web environment** (`web/.env.local`; see SPEC.md for details):

- Database and auth: `DATABASE_URL`, `BETTER_AUTH_SECRET`, `BETTER_AUTH_URL`,
  `NEXT_PUBLIC_APP_URL`.
- Social login: `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` (optionally `GOOGLE_*`).
- Email and push: `RESEND_API_KEY`, `EMAIL_FROM`, `NEXT_PUBLIC_VAPID_PUBLIC_KEY`,
  `VAPID_PRIVATE_KEY`, `VAPID_SUBJECT`.
- Cron and agent tuning: `CRON_SECRET`, plus the optional `TALLY_SYNC_INTERVAL_SECONDS`
  and `TALLY_MIN_AGENT_VERSION`.

Without Resend, emails are not sent. In development, email and password sign-in is also
available.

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
- Every push to `main` deploys to Vercel. The build (`web/scripts/build-agent.sh`)
  reproducibly cross-compiles the agent for darwin and linux on amd64 and arm64 (pinned,
  checksum-verified Go toolchain) and publishes the tarballs, `checksums.txt` and
  `version.txt` under `/downloads`. It publishes `release.txt{,.sig}` only if its binaries
  match the signed manifest byte for byte.
- Installed agents pick up a signed release within a day; unsigned builds are never
  pushed to them.

### Repo layout

```
agent/          Go agent: cmd/tally, internal/{cli,runtime,providers,service,upload,pricing,…}
  docs/         per-provider integration notes
  VERSION       agent release version
web/            Next.js app: src/app (pages + /api), src/db (Drizzle schema), drizzle/ (migrations)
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
