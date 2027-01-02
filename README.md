# Tally

<p align="center">
  <img src="assets/social-preview.png" alt="Tally dashboard: API-equivalent value by month, split by AI coding tool" width="820">
</p>

<p align="center">
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-ff5a1f"></a>
  <img alt="Self-hosted" src="https://img.shields.io/badge/self--hosted-yes-000000">
  <img alt="Platforms: macOS and Linux" src="https://img.shields.io/badge/agent-macOS%20%7C%20Linux-000000">
  <img alt="Built with Go and Next.js" src="https://img.shields.io/badge/built%20with-Go%20%2B%20Next.js-000000">
</p>

**Every token. Every dollar. Every machine.**

Tally tracks how much you use AI coding tools and what it costs, across all of your
machines and accounts, in one dashboard. A small agent runs on each machine. It reads the
usage logs and quota APIs your tools already have, and uploads only hourly totals.

Tally is self-hosted: you run the dashboard and its Postgres database on a machine you
control, and nothing is sent anywhere else. It is a single-user install with no sign-in,
so keep it on a private network (localhost, a VPN, a tailnet) or behind your own auth.

## Quick start

You need **Node 20+**, **pnpm 9+** and **Postgres 15+**. The agent is built with Go
1.27; if Go is not installed, the build downloads a pinned, checksum-verified toolchain.

```sh
git clone https://github.com/arnavprabhu/Tally.git
cd Tally/web

createdb tally                  # any empty Postgres database works
cp .env.example .env.local      # then edit it, see below
pnpm install
pnpm db:migrate                 # creates the schema
pnpm build:agent                # builds the agent downloads that /install.sh serves
pnpm build && pnpm start        # dashboard at http://localhost:3000
```

Set four values in `web/.env.local`:

| Variable | What to put |
|---|---|
| `DATABASE_URL` | Your Postgres, e.g. `postgresql://localhost:5432/tally` |
| `TALLY_OWNER_EMAIL` | Your email. The owner account is created on first run and alert emails go here |
| `NEXT_PUBLIC_APP_URL` | The URL you open the dashboard at. Use the address your other machines can reach |
| `CRON_SECRET` | Any long random string: `openssl rand -base64 32` |

Then, on every machine whose AI usage you want to track (including the server itself):

```sh
curl -fsSL http://localhost:3000/install.sh | sh     # use your NEXT_PUBLIC_APP_URL
tally login
```

The first command installs the agent and its background service. The second links the
machine through a device-code flow: it shows a code, you approve it at `/device` in the
browser, and syncing starts a few seconds later. Open `/dashboard` to see your usage.

**More than one machine.** Agents only talk to an `https` server (plain `http` is allowed
for localhost). To track other machines, put the dashboard behind HTTPS at a URL they can
reach, for example with `tailscale serve`, Caddy or any reverse proxy, and set
`NEXT_PUBLIC_APP_URL` to that URL before `pnpm build:agent` and `pnpm build`.

**Keep it running.** Run `pnpm start` under your service manager of choice (a systemd
user unit, launchd, pm2, Docker) and call the daily housekeeping job once a day:

```sh
curl -fsS -H "Authorization: Bearer $CRON_SECRET" http://localhost:3000/api/cron/daily
```

**Updating.** Pull, rebuild, restart:

```sh
sh scripts/update.sh     # git pull, install, migrate, rebuild the agent downloads and the app
# then restart `pnpm start` (or your service)
```

That is all: your agents update themselves from your server within a day (`tally update`
does it right away). They only accept a release signed by this project's release key, and
your server only offers one when the binaries it just built match that signed release
byte for byte. [Watch releases](https://github.com/arnavprabhu/Tally/releases) on GitHub
to hear about new versions.

### Want an agent to set it up for you? Copy this prompt

Paste this into a coding agent (Claude Code, Codex, Cursor, …) on the machine that will
host Tally:

```text
Set up Tally, a self-hosted AI usage and cost tracker, on this machine.
Repo: https://github.com/arnavprabhu/Tally. Read its README.md first and follow the Quick start.

1. Check the prerequisites: Node 20+, pnpm 9+ and a running Postgres 15+. If something is
   missing, tell me what you want to install and how, and wait for my OK.
2. Clone the repo and create an empty Postgres database named "tally".
3. Copy web/.env.example to web/.env.local and fill it in:
   - DATABASE_URL for the database you just created
   - TALLY_OWNER_EMAIL: ask me for my email
   - NEXT_PUBLIC_APP_URL: ask me whether I only want this machine tracked
     (http://localhost:3000) or other machines too (then I need an https URL they can
     reach; offer to set one up with tailscale serve or a reverse proxy)
   - CRON_SECRET: generate one with `openssl rand -base64 32`
   Never print the contents of .env.local or any secret.
4. In web/: pnpm install, pnpm db:migrate, pnpm build:agent, pnpm build. Then start the app
   so that it keeps running after you finish (a systemd user unit on Linux, a launchd
   agent on macOS) and confirm <APP_URL>/api/health returns 200.
   If a build stops once with a framework upgrade notice, run the same command again.
5. Install the agent: `curl -fsSL <APP_URL>/install.sh | sh`, then run
   `tally login --server <APP_URL> --no-browser`, show me the approval link and wait
   until I have approved it.
6. Run `tally sync` and `tally status`, and tell me which tools were detected.
7. Schedule the daily job: once a day, GET <APP_URL>/api/cron/daily with the header
   "Authorization: Bearer <CRON_SECRET>".
8. Finish with a short summary: the dashboard URL, how the app and the agent are kept
   running, how to update (git pull, rebuild, restart), how to stop or uninstall them,
   and the install command for my other machines.
```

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
`~/.config/tally/config.json` (mode 0600). Your install serves the full policy at `/privacy`.

---

## How it works

```
 your machines                                    your Tally server
┌───────────────────────────────┐                ┌─────────────────────────────────┐
│ tally daemon (launchd/systemd)│  hourly totals │ Next.js 16 · single-user        │
│  ├ reads local tool logs      │ ─────────────▶ │ /api/ingest → your Postgres     │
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
  Postgres 15+). Single-user owner account with no sign-in. Machines link through a device-code flow, and
  the server stores only the hash of each device token.
- **[`SPEC.md`](SPEC.md)** is the contract between the two: the schema, the HTTP API, the
  privacy rules and the agent CLI.

## The agent

```
tally login [--server URL]          link this machine (browser device-code flow)
tally server [URL]                  show, or set before login, the server this machine uses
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

**Updates.** Once a day the daemon asks its own server for the release manifest. It only
accepts a manifest signed with the project's offline release key (the public key is built
into the agent), then downloads the new binary from that server, checks its SHA-256
against the signed manifest and swaps it in place. No downloaded script is ever run, so a
compromised server can't push code to installed agents. A self-hosted server gets the
signed manifest for free: agent builds are reproducible, so `pnpm build:agent` on any
machine produces the exact binaries the release was signed for. To turn updates off, set
`TALLY_AUTO_UPDATE=0` or put `"auto_update": false` in `config.json`. To update right
away, run `tally update`.

**Installer options** (environment variables):

- `TALLY_INSTALL_DIR`: where to put the binary (default `~/.local/bin`).
- `TALLY_SKIP_SERVICE=1`: install the binary only.
- `TALLY_SERVER`: link to a different server than the one the installer came from.
- `TALLY_QUIET=1`: print less.

The installer refuses to run through `sudo`, because Tally is a per-user install.

## Development

**Requirements:** Go 1.27+, Node 20+, pnpm 9 and Postgres 15+. Any Postgres works: a
system package, Homebrew, Postgres.app or Docker. Create an empty database and point
`DATABASE_URL` at it.

```sh
# agent
cd agent
make build            # → bin/tally (version from agent/VERSION)
make test             # go test ./...
go run ./cmd/tally sync --dry-run

# web
cd web
cp .env.example .env.local   # set DATABASE_URL, TALLY_OWNER_EMAIL, CRON_SECRET
pnpm install
pnpm db:migrate       # creates the schema from drizzle/
pnpm build:agent      # optional: tarballs + installer under public/downloads
pnpm dev              # http://localhost:3000
pnpm typecheck && pnpm lint && pnpm build
pnpm db:generate      # after editing src/db/schema.ts → drizzle/*.sql
```

`pnpm db:normalize-models` and `pnpm db:backfill-pricing` rewrite historical rows; both
have dry runs (`node scripts/normalize-models.mjs --dry-run`,
`node scripts/backfill-pricing.mjs --dry-run`). See [Models and pricing](#models-and-pricing).

**Web environment** (`web/.env.local`; see SPEC.md for details).

- Database and owner: `DATABASE_URL`, `NEXT_PUBLIC_APP_URL` (the URL the dashboard is
  served at; `/install.sh` and the agent build read it) and `TALLY_OWNER_EMAIL` (the
  single account every request acts as; created on first run).
- Operator details (optional, shown on `/about`, `/privacy`, `/terms` and published in
  `/.well-known/security.txt`): `NEXT_PUBLIC_TALLY_OPERATOR`,
  `NEXT_PUBLIC_TALLY_OPERATOR_DESCRIPTION`, `NEXT_PUBLIC_TALLY_OPERATOR_STATE`,
  `NEXT_PUBLIC_TALLY_OPERATOR_COUNTRY`, `NEXT_PUBLIC_TALLY_CONTACT_EMAIL`. Left empty,
  the pages use neutral wording and name no contact.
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

Pricing is the LiteLLM table plus CodexBar fallbacks, refreshed with
`agent/scripts/update-pricing.sh` (or `make pricing` in `agent/`), which writes
`agent/internal/pricing/pricing.json` and copies it to `web/public/pricing.json` for
`GET /api/pricing`. Agents embed that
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
of truth, and each release is tagged `vX.Y.Z`.

- **One build for every install.** `pnpm build:agent` cross-compiles the agent for darwin
  and linux on amd64 and arm64 with a pinned, checksum-verified Go toolchain and writes
  the tarballs, `checksums.txt` and `version.txt` under `web/public/downloads/`, where
  `/install.sh` picks them up. Nothing about your install is compiled in (the installer
  tells each machine its server with `tally server URL`), so the same commit gives the
  same bytes on any host.
- **Signed releases.** [`agent/release/release.txt`](agent/release/release.txt) lists the
  SHA-256 of each release binary and is signed with the project's offline ed25519 key.
  When your build matches it, `pnpm build:agent` publishes `release.txt{,.sig}` next to
  the downloads; the installer and every agent verify that signature before installing.
  If you build from a commit that changed agent code without a signed release (or with
  your own changes), nothing is published and agents simply stay on the version they have.
- **Cutting a release (maintainers and forks).** Enable the repo hooks once per clone
  with `git config core.hooksPath .githooks`. Add release notes under `## Unreleased` in
  [`CHANGELOG.md`](CHANGELOG.md) and stage it alongside your changes. Any commit that
  changes shipped agent code then promotes `## Unreleased` to `## vX.Y.Z — YYYY-MM-DD`,
  bumps the **patch** version, signs the release (`scripts/sign-release.sh`) with
  the key at `~/.config/tally-release/signing.key` and tags it `vX.Y.Z`. Push with
  `git push --follow-tags`: the [release workflow](.github/workflows/release.yml) rebuilds
  the tag, checks it against the signature and publishes a GitHub release with those notes. `TALLY_NO_RELEASE=1 git commit …`
  commits agent code without releasing it; `scripts/bump-version.sh minor|major` bumps
  further. A fork that changes the agent needs its own key, because agents only trust
  the keys compiled into them:

  ```sh
  cd agent
  go run ./scripts/releasesign keygen -key ~/.config/tally-release/signing.key   # prints the public key
  ```

  Put the printed key in `PublicKeys` in `agent/internal/release/release.go` and in
  `RELEASE_PUBLIC_KEYS` in `web/src/lib/release-keys.ts`, and reinstall your agents once
  so they carry it. The key never leaves your machine; back it up.

### Your own deployment notes

Keep anything specific to your install (hostnames, SSH and deploy runbooks) in a
`.deploy/` folder at the repo root. It is gitignored, so it never ends up in a commit or
a fork.

### Repo layout

```
agent/          Go agent: cmd/tally, internal/{cli,runtime,providers,service,upload,pricing,…}
  docs/         per-provider integration notes
  VERSION       agent release version
web/            Next.js app: src/app (pages + /api), src/db (Drizzle schema), drizzle/ (migrations)
  src/lib/server/  owner lookup (session.ts), ingest, alerts, push
  src/lib/model-name.mjs  model canonicalisation used on ingest
  scripts/      normalize-models.mjs, backfill-pricing.mjs, seed-demo.mjs, build-agent.sh
scripts/        repo tooling (update, version bump, release signing)
assets/         images for the README and the repo's social preview
.githooks/      pre-commit (agent version bump + release signing)
SPEC.md         shared contract between agent and web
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
  (plain http is allowed for localhost only). Builds are reproducible, so anyone can check
  that a signed release is exactly what the source produces.

Found a vulnerability? Please report it privately through the repository's
[security advisories](https://github.com/arnavprabhu/Tally/security/advisories/new)
rather than a public issue. See [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). Third-party notices ship with the agent (`tally licenses`) and are served
by every install at `/open-source`.
