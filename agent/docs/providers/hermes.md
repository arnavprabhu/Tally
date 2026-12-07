# Hermes Agent (`hermes`) and Nous Portal (`nous`)

Packages: `agent/internal/providers/hermes/` (blank import `providers/all/hermes.go`) and
`agent/internal/providers/nous/` (imported from `providers/all/llmapis.go`).

## `hermes` — model usage from Hermes' session store (local_logs)

**Source.** Each Hermes home has a `state.db` (SQLite, WAL). The provider reads every home it
finds: `~/.hermes` (plus `$HERMES_DATA_DIR_SUFFIX`), `$HERMES_HOME`, and `<root>/profiles/<name>`
for both roots. Option `homes` adds more (comma-separated). The DB is opened with
`mode=ro&query_only` (WAL read in place). If that fails, the db and its `-wal`/`-shm` files are
copied to a private temp dir. Only numeric columns plus `cwd`/`git_repo_root` are read. Message
content is never read.

**What Hermes records.** `hermes_state_usage.py` pushes each API call's usage delta through
one place, `update_token_counts`. That covers the main loop, auxiliary tasks (vision,
compression, titles, background review), delegated subagents, cron, gateway/Telegram and the
codex app-server runtime. Each delta is added into `session_model_usage` under the key
**(session, model, billing_provider, billing_base_url, billing_mode, task)**. The row keeps
`api_call_count`, input (uncached) / output / cache_read / cache_write / reasoning tokens,
`estimated_cost_usd`, `actual_cost_usd`, `first_seen` and `last_seen`. Hermes keeps **no
per-call table**: `messages.token_count` is always NULL. The `API call #N` lines in `agent.log`
rotate away (5 MB × 3).

**Mapping.**

| Tally field | Hermes |
|---|---|
| event | one `session_model_usage` row (+ one residual per session, see below) |
| `DedupeKey` | `hermes:<session>␟model␟provider␟base_url␟mode␟task`. It omits the home, so a session that Hermes' profile repair moved between homes is collapsed. |
| `Time` | `first_seen`, or `sessions.started_at` if that is missing. **Stable slot:** the row only grows, so the max-merged hour bucket grows with it and never double counts. Using `last_seen` would move a growing row into new hours, and the max-merge would keep it in the old ones too. |
| tokens | input = `input_tokens` (Hermes' canonical uncached input, which excludes cache read/write), cache read/write as stored. Reasoning is a subset of output in Hermes (OpenAI semantics), so it is split out with `SplitReasoning`: output−reasoning plus reasoning. |
| `Requests` | `api_call_count` |
| `CostUSD` | `actual_cost_usd` when > 0, else `estimated_cost_usd` when > 0. Otherwise `pricing.CostAt` with the upstream route (`openrouter`, `anthropic`, `openai`, …). Subscription routes (`cost_status=included`) therefore show API-equivalent value. |
| `Project` | basename of `git_repo_root`, else of `cwd` |
| `Model` | as recorded (e.g. `claude-opus-5-5`, `z-ai/glm-5.3-flash`, `cline-pass/…`) |
| route | the row's `billing_provider` / `billing_base_url`. **Aux rows recorded with neither** (route auto-detection sometimes stores an empty route, e.g. a ChatGPT title call) take the route of the session's earliest main-loop row for the same model, else the session's route if it names the same model. Without this they fell into an `Unknown route` API account. The `DedupeKey` keeps the recorded (empty) route. |

**Residuals.** Some sessions have aggregate counters with no matching route rows (pre-v20
data, and gateway updates that write absolute totals). For those, the remainder
`max(0, sessions.* − Σ rows)` is emitted at `started_at`, using the session's recorded model and
route. This is the same reconciliation Hermes' `/insights` does.

**Window.** Rows are cumulative, so every run re-emits all rows from the last 90 days
(`first_seen ≥ now−90d`, or `env.Since` if earlier). If only rows active since `env.Since` were
emitted, a bucket's fresh total could come out *below* the ledger value, and its growth would be
lost. This costs ~10 ms on a 115 MB store.

**Accounts: one per billing route** (provider `hermes`).

`AccountKey = core.AccountKey("hermes:<route>")`. The route is derived **only from the row's
recorded provider and base URL**, so a row's buckets never move between accounts. The account's
billing mode comes from the current logins and the recorded mode. Labels are
`Hermes Agent · <route>`:

| route | when | billing_mode |
|---|---|---|
| `nous` | provider `nous` or host `*.nousresearch.com` | subscription. Inference draws Nous credits. The plan price, credits and limits live on the **`nous` provider's** account, so real spend isn't counted twice. |
| `openai-codex` (label `ChatGPT (Codex)`) | provider `openai-codex` (aliases `chatgpt`, `chatgpt-codex`), or **any** provider whose base URL is `chatgpt.com` (that backend only accepts a ChatGPT login) | subscription. Priced at API-equivalent with the `openai` table, since Hermes records $0 (`cost_status=included`). |
| `copilot`, `xai-oauth`, `qwen-oauth`, `minimax-oauth`, `google-gemini-cli` | Hermes OAuth/plan logins (aliases `copilot-acp`/`github-copilot`, `gemini-cli` fold in) | subscription |
| `claude-subscription-directsdk-experimental` (label `Claude subscription (DirectSDK)`) | provider `claude-subscription*` or base URL `process://claude-subscription*`: Hermes' Claude-subscription plugin, which drives the Claude Pro/Max login through the official Claude Code CLI | subscription. The plan price and the 5h/weekly windows live on the **`claude` provider's** account. Cost is the native list-price estimate Hermes recorded (`cost_source=provider_cost_api`), else Anthropic list prices. The account key stays the recorded provider id, so a renamed plugin gets its own account. |
| `anthropic` | provider `anthropic` | api, unless Hermes runs on a Claude login: subscription (label `Claude (Pro/Max login)`) when the home has an OAuth source (an `auth.json` login or OAuth pool row, an OAuth-shaped `ANTHROPIC_TOKEN`/`CLAUDE_CODE_OAUTH_TOKEN` in the home's `.env`, `.anthropic_oauth.json`, or a signed-in Claude Code — `~/.claude/.credentials.json` or `oauthAccount` in `.claude.json` — unless `auth.adopt_external_logins: false`) and no usable API key (`ANTHROPIC_API_KEY` in `.env`, or an api-key pool row; a pool row seeded from an env var that is now empty is ignored). An OAuth `ANTHROPIC_TOKEN` wins over an API key, as in Hermes' `resolve_anthropic_token`. Values are classified by shape and dropped. |
| `cline` | host `api.cline.bot` | api. Subscription once `cline-pass/*` models were used. |
| `local` | lmstudio/ollama/vllm/…, or a loopback/private/`.local` base URL | free |
| `openrouter`, `openai`, `deepseek`, … / `custom` | everything else (custom endpoints on known vendor hosts are named after the vendor) | api |

The spec computes real spend as plan price for subscription accounts plus the API-equivalent
for api accounts. With these accounts, OpenRouter or Anthropic-API usage through Hermes counts
as real money, while Claude-subscription/Codex/Nous/local usage only adds API-equivalent value.

**Overlap with other providers (checked in the Hermes source):**

- Hermes calls Anthropic, ChatGPT/Codex, OpenRouter, etc. **directly over HTTP**. It writes
  nothing to `~/.claude/projects` or `~/.codex/sessions`, so there's no overlap with the
  `claude`/`codex` local-log providers. Plan *limits* (Codex 5h/weekly, Claude windows) still
  reflect Hermes usage; that's intended.
- The Claude-subscription plugin starts `claude -p … --no-session-persistence` per request, so
  Claude Code writes no transcript to `~/.claude/projects` and the `claude` provider never sees
  those calls: Hermes is their only owner. They do count toward the Claude plan windows the
  `claude` provider reports.
- `hermes sessions import` (foreign Claude/Codex transcripts) creates sessions **without token
  counters**, so nothing is double counted.
- **Exception — the codex app-server runtime; owner = `codex` provider.** The opt-in
  `model.openai_runtime: codex_app_server` hands main-loop turns to a `codex app-server`
  subprocess (inherited `CODEX_HOME`, non-ephemeral threads), so the codex CLI also writes
  them to `~/.codex/sessions` (originator `hermes`), where the `codex` provider counts them.
  The codex rollouts are the better source: they log every model call with its own time,
  while Hermes' app-server accounting stores only the turn's *last* call
  (`thread/tokenUsage/updated` → `last`, overwritten) as one API call. So Hermes skips
  main-loop rows (task `''`, routes `openai`/`openai-codex`/`custom*`) **and residuals** of
  sessions whose `sessions.model_config` holds a `codex_thread_id` (Hermes' durable thread
  binding, written after every app-server turn). Aux rows of those sessions stay with Hermes,
  because aux calls never go through codex. The signal is per session, not the home's current
  `config.yaml`: toggling the setting later must neither drop old direct-HTTP ChatGPT usage
  nor double count old app-server turns. Option `include_codex_app_server=true` keeps the rows
  (for example when Hermes points codex at a `CODEX_HOME` Tally doesn't read).
- ChatGPT usage over Hermes' **default** Codex transport (`codex_responses`, a direct HTTP call
  to `chatgpt.com/backend-api/codex` with Hermes' own OAuth login) appears **only** in
  `state.db`. Neither the `codex` provider nor any other local log sees it. Before this provider
  existed, that usage was invisible to Tally (only the Codex plan limits moved).
- The `clinepass`, `copilot` and `nous` providers only report limits/balances, so there's no
  token overlap. A `billing_api` provider for the same vendor key (e.g. the Anthropic Admin API)
  would include Hermes calls in its billed $. That's the same situation as any other tool using
  that key.

**Gaps.**

- Hour attribution is the hour of each (session, route) counter's **first** call. A
  multi-hour or multi-day session's later calls land in its first hour. This is inherent to
  Hermes' storage.
- Requests to `hermes proxy` from other apps aren't written to `state.db`.
- Remote Hermes backends (desktop app → `connections.json` remote) keep their own `state.db`
  on that host. Run the Tally agent there.
- The session-route fallback for route-less aux rows reads the session's *current* route,
  which a `/model` switch can change. It applies only when the session's model equals the aux
  row's model and there is no main-loop row for it, which in practice means never.
- Options: `homes`, `include_codex_app_server`.

**Validated on this Mac** (read-only, aggregates only, 2026-10-26): 1 home, 162 events,
5.5k API calls, 2026-09-24 → 2026-10-26, 15 projects, 5 route accounts (Anthropic API, ChatGPT
(Codex), Cline, Local models, OpenRouter). Top models by tokens:

| model | requests | tokens | cost |
|---|---|---|---|
| `claude-opus-5-5` | 2,681 | 577M (557M cache read) | $257.62, Hermes' estimate |
| `z-ai/glm-5.3-flash` (OpenRouter) | 1,575 | 366M | $13.09 |
| `cline-pass/deepseek-v4.1-flash*` | 488 | 34M | |
| `gpt-6*-sol`, `gpt-6-luna` (ChatGPT/Codex subscription) | 422 | 41M (2.29M input, 38.8M cache read, 91k output) | $11.40 API-equivalent |

The rest are local Qwen/GGUF models. Collect takes ~7 ms.

## `nous` — Nous Portal subscription (local_auth / api_key)

**Credential.** `tally keys set nous` / `NOUS_PORTAL_ACCESS_TOKEN`, else the Hermes Nous login,
read-only and **never refreshed** (refresh tokens are single-use). It looks in
`providers.nous` (also guest `connectors_token`) or OAuth entries of `credential_pool.nous` in
every home's `auth.json` (default, `$HERMES_HOME`, profiles), and in the shared cross-profile
store `<root>/shared/nous_auth.json` (`$HERMES_SHARED_AUTH_DIR`). Within a file, the first
**unexpired** candidate wins (`providers.nous`, then pool entries ranked by
`agent_key_expires_at`, `expires_at`, `priority`). An expired primary login therefore falls
through to a live pool token. Across files, the longest-lived token wins, because the shared
store is rewritten on each refresh. If every candidate has expired, the error is "login
expired". Opaque inference keys
(`auth_type=api_key`) are ignored because they can't read the account API. Stored
`portal_base_url` is trusted only on `*.nousresearch.com`; `NOUS_PORTAL_BASE_URL` /
`HERMES_PORTAL_BASE_URL` override it. Detect stays **false** until a Nous login exists, and
lights up as soon as `hermes auth add nous` / `hermes model` → Nous Portal writes one.

**Endpoint.** `GET <portal>/api/oauth/account`, the same one Hermes'
`hermes_cli/nous_account.py` uses.

| Tally | account payload |
|---|---|
| Account | label = `user.email` (else org name); key = sha(email \| user.id \| token). Plan = `subscription.plan`, else `Tier N`, else `Subscription`. `PlanMonthlyUSD` = `subscription.monthly_charge` (or `paid_service_access.subscription_monthly_charge`). |
| billing_mode | `free` for `account_tier=anonymous` (guest) or an unpaid active plan. `subscription` for a plan, monthly credits, a monthly charge, or a usage-window plan. Otherwise `api` (credits only). |
| `daily` / `weekly` / `monthly` / `monthly_top_tier` | `usage_window.gauges[]` `{id: day/week/month/top_tier, used_bp 0–10000, resets_at_ms}` → `used_percent = used_bp/100`. Other ids become `window_<id>`. Invalid gauges are dropped, like Hermes' `parse_gauges`. |
| `monthly` (or `monthly_credits` if a month gauge exists) | subscription credits used / `monthly_credits` (usd), resets `current_period_end` |
| `credits_rollover`, `credits`, `credits_total` | balances: rollover, top-up (`purchased_credits_remaining`), `total_usable_credits` |
| `member_spend_cap` | org per-member cap: `member_spend_usd` / `member_spend_cap_usd` |

**Not used:** `/api/billing/subscription` and `/api/billing/state` (raw, undocumented shapes;
some need the `billing:manage` scope). There are also the `x-nous-credits-window-gauges` inference
response headers, which are the same gauges.

**Other Hermes-held subscription logins.** `auth.json` can also hold Codex, xAI, Qwen, MiniMax,
Gemini-CLI and Copilot logins. Their plan limits belong to the existing `codex` / `grok` /
`copilot` / `gemini` / `minimax` providers, so they're not duplicated here. Those providers
don't currently read `~/.hermes/auth.json`. A user who signed in *only* through Hermes therefore
gets Hermes usage (above) but no plan limits for those vendors.
