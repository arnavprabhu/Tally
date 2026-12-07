# Tally — AI usage & cost tracker (build spec / shared contract)

Tally collects AI usage (tokens, API-equivalent cost, plan limits, real spend) from many
machines and accounts and syncs it to one web dashboard. It is a private, self-hosted,
single-user install; the `user.plan` column is left over from the earlier hosted build.

## Repo layout (monorepo)

```
SPEC.md                 this file — the contract every part follows
web/                    Next.js 16 (App Router, TS, Tailwind v4, pnpm) — self-hosted on tally-server, Tailscale-only
  src/db/schema.ts      Drizzle schema (Postgres)  ← CONTRACT, owned by lead
  src/db/index.ts       drizzle client (node-postgres)
  drizzle/              generated SQL migrations (drizzle-kit)
  src/lib/server/session.ts  single-user owner lookup (no sign-in)
  src/lib/model-name.mjs     model-name canonicalisation used on ingest
  src/app/api/**        HTTP API (ingest, device auth, export, push, cron)
  src/app/**            UI pages
  scripts/              restore-dump.mjs, normalize-models.mjs, backfill-pricing.mjs, build-agent.sh
agent/                  Go 1.27 CLI + daemon `tally` (macOS + Linux, CGO_ENABLED=0)
references/CodexBar/    reference implementation (Swift) of ~130 provider integrations — READ ONLY
```

## Stack decisions
- Hosting: **self-hosted on `tally-server`** (Ubuntu 26.04) at `https://tally.example.com` (Tailscale-only, via `tailscale serve`). Next.js runs as the systemd user unit `tally-web` on `127.0.0.1:3000`; Postgres 18 runs on the same host, listening on localhost only. The repo is mirrored at `~/projects/Tally` on that host.
- DB: local Postgres 15+ (18 on `tally-server`). Env: `DATABASE_URL`. ORM: drizzle-orm + `pg` (node-postgres driver). Migrations: drizzle-kit (`pnpm db:generate`, `pnpm db:migrate`).
- Auth: **none**. Single-user install: every request acts as the owner account named by `TALLY_OWNER_EMAIL` (default `owner@example.com`). No sign-in, sessions, passwords or OAuth. Agents still authenticate with device tokens minted by the device-code flow and approved at `/device`.
- Email: Resend (`RESEND_API_KEY`, `EMAIL_FROM`). If key missing → log to console, never crash.
- Push: Web Push (VAPID) via `web-push`. Env: `NEXT_PUBLIC_VAPID_PUBLIC_KEY`, `VAPID_PRIVATE_KEY`, `VAPID_SUBJECT`.
- Cron: alerts are evaluated **on every ingest** for that user (real time); a daily endpoint `/api/cron/daily` (auth: `Authorization: Bearer $CRON_SECRET`) handles cleanup + daily-budget rollovers and can be called by a local scheduler.
- App URL env: `NEXT_PUBLIC_APP_URL` (defaults to `http://localhost:3000`; production `https://tally.example.com`).

## Privacy rule (hard requirement)
Only numbers + labels ever leave a machine: provider, model, project name (basename of the repo/cwd), hostname, timestamps (hour buckets), token counts, request counts, cost, plan-limit percentages/reset times, account label (email or org name the provider reports — user can rename/hide). **Never** prompts, completions, code, file paths beyond the project basename, API keys, OAuth tokens or cookies. API keys for API-billing providers stay on the machine (agent config, 0600).

## Concepts
- **Device**: one machine running the agent. Authenticated by a device token `tly_<43 base64url chars>`; server stores sha256(token) only.
- **Provider**: an AI service id (lowercase slug, matches CodexBar folder name lowercased, e.g. `claude`, `codex`, `cursor`, `gemini`, `openrouter`, `openai`, `copilot`).
- **Harness vs provider**: a *harness* is the client that produces usage (`opencode`, `kilo`, Claude Code, Codex CLI); a *provider* is the service that serves or bills the model (`claude`, `openai`, `opencodego`). `opencode` is the harness; `opencodego` is the OpenCode Go provider subscription. They are distinct provider ids and must never be merged or relabelled as one.
- **Provider account**: one login/billing account at a provider, identified by `account_key` = stable opaque string computed by the agent (sha256 hex of the provider's account id/email, first 16 chars) + human `label` (email/org name). The same account seen from two machines merges into one row (per user).
- **Usage bucket**: totals for (device, provider, account, model, project, hour). The agent always uploads the **absolute total** for a bucket (idempotent upsert, last write wins). Buckets from different devices never double count because device_id is part of the key.
- **Limit snapshot**: current state of a plan quota window (e.g. Claude `session` 5h, `weekly`, `weekly_opus`; Codex `primary`/`secondary`; Cursor `monthly`; API `credits` balance).
- **Cost bases**:
  - `api_equiv_usd` — what the tokens would cost at public API list prices (computed by agent from pricing table). Always available for token-based sources.
  - **Real spend** — subscription plan price (prorated per day: monthly_price * 12 / 365) for accounts with `billing_mode='subscription'`, plus actual billed $ for `billing_mode='api'` accounts (rows with `source='billing_api'` if present for that account+day, else the api_equiv estimate from local logs).

## Database (Postgres) — see web/src/db/schema.ts for exact definitions
Legacy tables: `user`, `session`, `account`, `verification` are left from the earlier hosted multi-user build. Nothing writes the session/account/verification tables now; `user` holds the single owner row (`TALLY_OWNER_EMAIL`) and `user.plan` defaults to 'free'.
App tables:
- `devices` (id uuid pk, user_id → user.id cascade, name, hostname, os, arch, agent_version, token_hash unique, last_seen_at, created_at, revoked_at)
- `device_codes` (device_code pk (random 32B base64url), user_code unique (format `ABCD-EFGH`, no ambiguous chars), status 'pending'|'approved'|'denied'|'consumed', user_id null, device_id null, token_plain (legacy, always null: the device token is minted at poll time and only its hash is stored), client_name, hostname, os, arch, expires_at (15 min), created_at)
- `provider_accounts` (id uuid pk, user_id, provider, account_key, label, plan_name, billing_mode 'subscription'|'api'|'free'|'unknown', plan_monthly_usd numeric null, hidden bool, created_at, updated_at; unique(user_id, provider, account_key))
- `usage_hourly` (user_id, device_id, provider_account_id null, provider, model, project ('' when unknown), hour timestamptz (UTC, truncated), source 'local_log'|'billing_api'|'provider_api', input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens (bigint), requests int, cost_usd numeric(14,6), updated_at; PK(device_id, provider, account_key_text, model, project, hour, source)). `account_key_text` duplicated for the PK so NULL-free. Model names are canonicalised on ingest by `web/src/lib/model-name.mjs`: router prefixes (`cline-pass/`, `deepseek/`, `nvidia-`, `vmc/`, `cw-`), deployment tags (`-1017`), fallback aliases (`-contributor-fallbacks`), role/release tags (`-trial`, `-preview`, `-control`, `-build`, `-thinking`), reasoning-effort suffixes (`-xhigh/-high/-medium/-low`), context-window tags (`[1m]`, `-900k`), `:free`, and local quantisation/build tags (`Q4_K_XL`, `oQ6e`, `MLX-4bit`, `nvfp4`, `GSQ-RCO`, `Sushi`, `REAP`, `splash`, `coder`, `pi-adapted`, …) collapse to one model name, as do local aliases (`qwen35b`, `lfm2.5-24b-a2b`, the Nemotron sizes, the ornith base, swift builds). There are 89 distinct model names in the database today. Historical rows: `pnpm db:normalize-models` (dry run `node scripts/normalize-models.mjs --dry-run`).
- `limit_snapshots` (id, user_id, device_id, provider_account_id, provider, account_key, window ('session','weekly','weekly_opus','monthly','daily','credits',…free text), label, used_percent numeric null, used numeric null, limit numeric null, unit text ('percent','usd','requests','tokens','credits'), resets_at timestamptz null, captured_at; unique(user_id, provider, account_key, window) — latest wins; history kept in `limit_history` (same cols, append, pruned to 30 days by daily cron)).
- `alert_rules` (id uuid, user_id, kind 'spend'|'limit', name, scope 'all'|'provider'|'account'|'device', scope_value text null, period 'day'|'week'|'month' (spend only), amount_usd numeric (spend), cost_basis 'api_equiv'|'real' (spend), window text null (limit), threshold_pct int[] default {50,80,100} (spend) / threshold (limit uses threshold_pct too: fire when used_percent ≥ each), channels text[] default {email,push}, enabled bool, created_at)
- `alert_events` (id, rule_id cascade, user_id, period_key text (e.g. '2026-10-26' / '2026-W44' / '2026-10' / limit: resets_at iso), threshold int, value numeric, fired_at; unique(rule_id, period_key, threshold))
- `push_subscriptions` (id, user_id, endpoint unique, p256dh, auth, user_agent, created_at)
- `user_settings` (user_id pk, timezone text default 'UTC', email_alerts bool true, push_alerts bool true, weekly_summary bool false, currency 'USD')

## Pricing
`agent/internal/pricing/pricing.json` is generated from LiteLLM's model price table plus CodexBar fallbacks by `agent/scripts/update-pricing.sh` (or `make pricing` in `agent/`), which also copies it to `web/public/pricing.json` for `GET /api/pricing`. Current version `2026.12.04-c44b7c96`, 3,730 models. Agents embed the table at build time, so a refresh means rebuilding and reinstalling them (Mac, `tally-server`, `linux-box`).

**Prices are dated.** Prices change, and agents re-read old usage constantly (48h overlap on every sync, the 90-day scan of a fresh install, a second machine), so cost is a function of when the usage happened, never of when it was synced. `pricing.json` holds the latest prices in `models`/`aliases` and every superseded value in `history`, each with the time it stopped applying (`until`); `pricing.CostAt(provider, model, at, tokens)` resolves against the price in effect at `at`. The generator maintains the history: whatever a regeneration changes or drops is recorded with `until` = the regeneration time (`pricing.Supersede`), so a price change only affects usage after it and a re-sync reproduces the cost a bucket already has. A model new to the table has no history; its first known price also covers its earlier usage. Never regenerate into an empty file (that discards the history); it can be rebuilt from old copies with `go run ./scripts/genpricing -replay old.json,…,current.json`. To treat a change as the correction of a wrong price, delete its `history` entry by hand. Prices read from a live vendor catalog (OpenCode Go) are kept in a per-machine journal in the state dir (`pricing.Journal`) with the same rule: a change applies from the sync that first saw it.

Historical rows with `cost_usd = 0`, tokens and a known price can be repriced with `pnpm db:backfill-pricing` (dry run `node scripts/backfill-pricing.mjs --dry-run`); only those rows are touched, each at the price in effect in its own hour.

## HTTP API (web/src/app/api) — agent ⇄ server contract
All agent calls: JSON, `User-Agent: tally-agent/<ver> (<os>/<arch>)`. Authenticated agent calls send `Authorization: Bearer <device token>`. Errors: `{ "error": "message" }` with 4xx/5xx.

1. `POST /api/device/start` — body `{client_name, hostname, os, arch, agent_version}` → `{device_code, user_code, verification_uri: "<APP_URL>/device", verification_uri_complete: "<APP_URL>/device?code=ABCD-EFGH", expires_in: 900, interval: 3}`
2. Browser page `GET /device?code=ABCD-EFGH` (no sign-in) shows the code + hostname and **Approve / Deny** buttons. Approve creates the `devices` row (name = hostname) with a placeholder token hash that no token can match; the real token is minted at poll time and only its SHA-256 is stored.
3. `POST /api/device/poll` — body `{device_code}` → 428 `{error:"authorization_pending"}` | 403 `{error:"access_denied"}` | 410 `{error:"expired_token"}` | 200 `{token, device_id, user: {email, name}}` (one time; mints the token, stores only its SHA-256 on the device row, sets status consumed).
4. `POST /api/ingest` (bearer) — body:
```json
{
  "agent_version": "0.1.0",
  "device": {"hostname": "dev-macbook", "os": "darwin", "arch": "arm64"},
  "accounts": [{"provider":"claude","account_key":"3f9a…","label":"me@x.com","plan_name":"Max 20x","billing_mode":"subscription","plan_monthly_usd":200}],
  "usage": [{"provider":"claude","account_key":"3f9a…","model":"claude-sonnet-4-5","project":"Tally","hour":"2026-10-26T15:00:00Z","source":"local_log",
             "input_tokens":1,"output_tokens":2,"cache_read_tokens":3,"cache_write_tokens":4,"reasoning_tokens":0,"requests":5,"cost_usd":0.12}],
  "limits": [{"provider":"claude","account_key":"3f9a…","window":"session","label":"5-hour","used_percent":42.5,"used":null,"limit":null,"unit":"percent","resets_at":"2026-10-26T18:00:00Z"}]
}
```
   `account_key` may be `""` (unknown account → server uses/creates a per-provider "default" account row with label "<Provider> (unknown account)"). Accounts referenced in usage/limits but not listed are auto-created. Server never overwrites a user-edited `label`/`plan_monthly_usd`/`billing_mode` (track `user_edited` bool). Limits: max 5000 usage rows + 500 limits per request (agent chunks). Response `{ok:true, accepted:{usage:n,limits:n}, server_time}`. Side effects: device.last_seen_at/agent_version update, upserts, then evaluate alert rules for this user (await, but errors swallowed+logged).
5. `GET /api/agent/config` (bearer) → `{sync_interval_seconds: 300, min_agent_version: "0.1.0", pricing_version: "…"}`.
6. `GET /api/pricing` (public, cached 1h) → the same pricing JSON format the agent embeds (`agent/internal/pricing/pricing.json`), copied to `web/public/pricing.json` at build.
7. `GET /install.sh` (public) → shell installer: detects OS/arch, downloads `<APP_URL>/downloads/tally_<os>_<arch>.tar.gz`, verifies it against `<APP_URL>/downloads/checksums.txt` (aborts on mismatch), extracts only the `tally` member, installs to `~/.local/bin/tally` (or `$TALLY_INSTALL_DIR`), then runs `tally service install` (an interactive install asks first, default yes; skipped with `TALLY_SKIP_SERVICE=1` or `CI`, not asked with `TALLY_YES=1`; a failure is a warning, not an install failure) and prints `tally login` if the machine isn't linked. Refuses `curl … | sudo sh` (per-user install) unless `TALLY_ALLOW_ROOT=1`. The embedded server URL comes only from configuration (`NEXT_PUBLIC_APP_URL`, never the request Host in production; 503 if unset); served `no-store`. `<APP_URL>/downloads/version.txt` holds the release semver (from `agent/VERSION`, read by pre-0.3 updaters). `<APP_URL>/downloads/release.txt` + `release.txt.sig` are the signed release manifest (`tally-release v1`, `version X.Y.Z`, one `sha256 <os>_<arch> <hex of the binary>` line per platform; base64 ed25519 signature over the exact bytes), published only when the server's reproducible build matches the manifest committed in `agent/release/`, which is signed offline by the maintainer.
8. `GET /api/export.csv?from&to&group=…` (owner; no auth) → CSV of usage_hourly joined with labels.
9. `POST /api/push/subscribe`, `DELETE /api/push/subscribe` (owner; no auth).
10. `GET /api/cron/daily` (CRON_SECRET).

## Agent CLI (`agent/`, binary `tally`)
Commands: `tally login [--server URL]` (device-code flow, opens browser, saves token), `tally logout`, `tally status` (server, device, last sync, detected providers), `tally sync [--dry-run] [--provider x]` (collect + upload once; dry-run prints the JSON payload), `tally daemon` (loop every N s, default 300, jittered; exponential backoff on errors), `tally service install|uninstall|status` (launchd `~/Library/LaunchAgents/com.tally.agent.plist` on macOS, gui domain with user-domain fallback over SSH; on Linux a systemd user unit `~/.config/systemd/user/tally.service` with lingering enabled when allowed, a system unit for root, or an `@reboot` crontab entry plus a detached daemon when systemd is unavailable; idempotent; the daemon idles until login and wakes within seconds of a config change; one daemon per state dir via `daemon.lock`), `tally providers` (list all providers, whether detected/enabled, what kind), `tally providers enable|disable <id>`, `tally keys set <provider>` (reads key from stdin/prompt with no echo, stores in config) / `tally keys rm <provider>` / `tally keys ls` (masked), `tally version`, `tally update [--check] [--force]` (fetches `release.txt` + `.sig`, verifies the signature against the public key(s) compiled into the agent, downloads this platform's tarball, checks the extracted binary's sha256 against the manifest, atomically replaces the running binary and restarts the service; it never runs a downloaded script). The server URL must be https (http only for loopback); redirects to another host or scheme are refused; `tally logout` revokes the token server-side (`POST /api/device/revoke`) before clearing it. The daemon also checks once a day (+ up to 1 h jitter, persisted in `update.json`, retried hourly when offline) and, if a newer version is published, installs it and re-execs itself; dev builds, unwritable or package-managed installs, `TALLY_AUTO_UPDATE=0` and `"auto_update": false` opt out; a release that fails to install is not retried for 24 h.
Paths: config `~/.config/tally/config.json` (0600) — `{server, device_id, token, sync_interval_seconds, providers: {id: {enabled: bool, api_key?: string, options?: {}}}}`; state/cache dir `~/.local/state/tally/` (per-file parse cache, last-uploaded bucket hashes, last sync result, log file `agent.log`). Respect `XDG_CONFIG_HOME`/`XDG_STATE_HOME`, `TALLY_SERVER`, `TALLY_TOKEN`, `TALLY_CONFIG_DIR`.
Env overrides of provider keys: each API-key provider documents its env var (e.g. `OPENROUTER_API_KEY`) — agent uses config key first, then env var.

### Provider interface (agent/internal/core/provider.go — CONTRACT)
Providers live in `agent/internal/providers/<id>/` and self-register in `init()` via `core.Register(...)`. Each provider group has one blank-import file `agent/internal/providers/all/<group>.go`. Providers must:
- Be safe/no-op when the tool isn't installed (Detect → false).
- Never trigger a macOS Keychain GUI prompt in the background daemon (use `security find-generic-password` only when `env.Interactive` is true OR the user gave explicit per-provider Keychain opt-in via a documented provider option, e.g. `tally providers set claude keychain=1`; merely enabling a provider is not consent; prefer files).
- Never read browser cookies (out of scope for v1).
- Never send anything except via the returned Result.
- Respect `ctx` timeouts (10s per HTTP call; whole Collect budget 60s).
- For local logs: emit per-event `UsageEvent`s with a `DedupeKey` when the source repeats events; the core aggregates into hour buckets and caches per-file parses by (path, size, mtime) — use `env.Cache` helpers so unchanged files aren't re-read.
- Compute cost with `pricing.CostAt(provider, model, eventTime, tokens)` unless the source reports cost itself. Never price usage without its time (`pricing.Cost` is the latest price and would re-price history).

## Web UI
Design language: **black & white first** (pure #000/#fff + grays only for disabled/secondary text) with **one signal accent**, orange `--accent` (#ff5a1f light / #ff6a2b dark, black text on it), used sparingly: primary buttons, the logo mark, text selection, the lead chart series, and limit meters ≥80%. Red `--danger` only for over-limit (≥100%) and destructive hovers; green `--ok` only for the "online" dot. Color never carries meaning alone: chart series are still told apart by fill patterns/hatching, solid vs outline, dash styles, and states keep their labels/hatching. **Brutalist**, square corners (`border-radius: 0` globally), straight lines, thick 2px borders, hard offset shadows (e.g. `4px 4px 0 #000`), monospace-heavy typography (headings in a grotesk like "Inter Tight"/"Space Grotesk" uppercase; numbers in "JetBrains Mono"/"IBM Plex Mono"), dense grid layout, visible grid lines. Dark mode and light mode (system default + toggle, persisted). Charts are hand-rolled SVG (no chart lib), straight lines/bars only, no curves.
Model-family colors (`web/src/lib/model-colors.ts`) are fixed brand colors and a recognition aid only (charts still name every series): Claude `#D97757`, ChatGPT/Codex/OpenAI `#3A8BCD`, Google/Gemini `#21A366`, Meta `#0668E1`, MiniMax `#FF6452`, Kimi/Moonshot navy `#0B1F3A`, Qwen (cloud and local) `#FF6B00`, Stepfun `#02F5E7`, DeepSeek `#4D6BFE`, Amazon/Bedrock `#FFD400`, Grok/xAI `#8B5CF6`, Tencent/Hunyuan `#A8D8FF`, Inkling `#2F4F4F`, Mistral `#FF0000`, NVIDIA/Nemotron `#76B900`. Unknown families keep the categorical palette.
Pages: `/` landing (what it is, install one-liner, dashboard link), `/device` (approve a machine, no sign-in), `/dashboard` (overview: period picker today/7d/30d/month/custom; totals: real spend, API-equivalent value, tokens, requests; time-series bars; breakdown tables by provider, model, machine, account, project; live plan limits with % bars and reset countdowns), `/dashboard/models`, `/dashboard/machines` (devices list, last seen, rename, revoke, add-machine instructions), `/dashboard/accounts` (provider accounts: label, plan, billing mode, monthly price editable, hide), `/dashboard/limits` (all limit windows, history sparkline), `/dashboard/alerts` (budget/limit rules CRUD, recent alert events, enable push), `/dashboard/settings` (timezone, notifications, export CSV), plus the public pages `/providers`, `/guides`, `/compare`, `/about`, `/how-it-works`, `/docs`, `/privacy`, `/terms`, `/cookies`, `/open-source`.
