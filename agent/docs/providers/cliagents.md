# CLI coding-agent providers

Packages: `agent/internal/providers/<id>/` (shared helpers in `providers/cliagentkit/`,
test fixtures in `cliagentkit/kittest/`, blank imports in `providers/all/cliagents.go`).

OpenCode is the harness; OpenCode Go (`opencodego`) is the separate provider subscription.
Their rows are split by the OpenCode DB's backend id (`opencode-go` vs everything else) and
must never be merged.

Rules every provider follows:

- Read-only. Files are opened read-only, SQLite DBs with `mode=ro&query_only`; OAuth tokens are
  **never refreshed or written**. An expired token means limits are skipped, and the agent logs
  "run <tool> once to refresh".
- No Keychain access from the daemon. The only Keychain-adjacent call is `gh auth token`
  (Copilot), and it runs only when `env.Interactive` is true.
- Local-log events use `AccountKey ""`. The logs don't record which login produced them, and
  moving history to a different account later would double count.
- Projects are always `core.ProjectName(cwd)` (basename only).
- Cost uses the cost the tool recorded when it's > 0 (OpenCode/Kilo/Pi record API-rate cost).
  Otherwise it uses `pricing.CostAt`. Multi-backend agents pass the backend id
  (e.g. `openrouter`, `bedrock`) via `cliagentkit.PricingProvider`, so hosted-route prices are
  used.
- Token buckets are disjoint: input excludes cache reads; output excludes reasoning
  (OpenAI-style counts are split).

| id | name | data source | kind | setup | status |
|---|---|---|---|---|---|
| `gemini` | Gemini CLI | Logs: `~/.gemini/tmp/<project>/chats/session-*.json(l)` (per-message `tokens`, project from `.project_root`). Limits: `~/.gemini/oauth_creds.json` → `POST cloudcode-pa…/v1internal:loadCodeAssist` (tier, project) + `:retrieveUserQuota` → `daily_pro` / `daily_flash` / `daily_flash_lite` (% used, reset). Account = id_token email; plan = `paidTier.name` or Free/Paid/Workspace/Legacy. | local_logs, local_auth | Nothing. Use Gemini CLI with Google login. API-key/Vertex auth → logs only. | **implemented**. The token is not refreshed: if it's expired, quota is skipped until `gemini` runs. The CodexBar fallback of finding the project through cloudresourcemanager is not ported. |
| `opencode` | OpenCode | Logs: `~/.local/share/opencode/opencode.db` (`OPENCODE_DB`, `XDG_DATA_HOME`, option `db_path`). Legacy `message`+`step-finish` parts (one event per step) plus v2 `session_message` rows not already covered. `opencode-go` rows are excluded (they go to `opencodego`). Limits (optional): Console API with a pasted cookie. `/console/api/orgs` → `go/status` (5h/weekly/monthly) → `billing/status` (Zen balance) → `usage/summary?range=30d` (window `spend_30d`). | local_logs, api_key | Optional: open opencode.ai/console, DevTools → Network → copy the `Cookie` request header (needs `auth=` or `__Host-console_session=`). Run `tally keys set opencode`, or set `OPENCODE_COOKIE`. Option `workspace_id` (or env `OPENCODE_WORKSPACE_ID`) pins a workspace. | **implemented** (logs). Console path is **manual-credential**. |
| `opencodego` | OpenCode Go | Logs: `opencode-go` rows from the OpenCode DB. Cost: live `GET https://opencode.ai/inference/go/v1/models` prices (USD/1M → USD/token) by model id and canonical id, falling back to the embedded table for unlisted models; a recorded cost still wins. Limits: official `GET https://opencode.ai/inference/go/v1/usage` → `session` (rolling 5h), `weekly`, `monthly`, each with `status` (`ok`/`rate-limited`, shown in the label) and `resetsAt`. The token comes from OpenCode's own store: v2 `credential` table (`opencode-go` key, or unexpired `opencode` OAuth), else legacy `auth.json` `opencode-go` (`type: api`). | local_logs, local_auth, api_key | Nothing if you logged in to Go with `opencode auth login` (the key stays in OpenCode's store). Otherwise use `tally keys set opencodego` or `OPENCODE_API_KEY`. | **implemented**. Detect is gated on Go evidence (key/credential/rows, ≤40 ms query). |
| `pi` | Pi | Logs: Pi/OMP JSONL transcripts. Roots: `~/.pi/agent/sessions`, `~/.omp/agent/sessions` (`PI_CONFIG_DIR`), `~/.local/share/omp/sessions`, `~/.omp/profiles/*/(agent/)sessions`, `PI_CODING_AGENT_DIR/sessions`, `PI_CODING_AGENT_SESSION_DIR`, option `session_dirs`. Takes assistant `message.usage`, model from the message or the last `model_change`, and project from the `session` cwd. Dedupe key `sessionId:entryId` across roots. | local_logs | Nothing | **implemented**. Pi has no account or quota. Process-environment root discovery from CodexBar is not ported. |
| `uraioncode` | UraionCode | Logs: UraionCode's usage ledger, `~/.local/share/uraioncode/uraioncode.db` table `usage` (`URAIONCODE_DATA_DIR`, `XDG_DATA_HOME`, option `db_path`); one event per finished model step for the CLI, `uraioncode serve` and the desktop app, which share the database. Tokens are already disjoint; cost is the one UraionCode recorded (metered API, or the Claude-subscription estimate), else list price. Builds from before the ledger are read from `step-finish` parts. Project = the project's worktree folder, else the session's folder; Cowork tasks are project `cowork`. One account per billing route: ChatGPT subscription, Claude subscription, local models (providers whose `baseURL` in UraionCode's config is loopback, plus oMLX/Ollama/LM Studio/…), and each API provider. Turns run by the `claude-code` passthrough are skipped: the user's own Claude Code logs them under `~/.claude` and the `claude` provider counts them (option `include_claude_code=true` to count them here instead). Limits: ChatGPT windows and credits from `chatgpt-ratelimits.json` (the last response's `x-codex-*` headers), only when the Codex CLI is not signed in (option `chatgpt_limits=on/off`). | local_logs | Nothing | **implemented**. Subscription routes carry no plan price, so a plan Tally already prices under `codex`/`claude` is not counted twice; set it on the account if UraionCode is your only client for it. |
| `amp` | Amp | Limits only. The access token (`AMP_API_KEY` / `tally keys set amp`, or the Amp CLI's `~/.local/share/amp/secrets.json`) → `POST https://ampcode.com/api/internal?userDisplayBalanceInfo`. Without a token it runs `amp usage` (15 s timeout, `NO_COLOR=1`) if the CLI is installed. The display text is parsed into `daily` (Amp Free, % or $), `monthly` (agent $), `monthly_orb` (orb hours), `credits` and `credits_ws_<workspace>` balances. Account = "Signed in as" email. | local_auth, api_key | Nothing if the Amp CLI is installed and signed in. Otherwise create an access token in ampcode.com settings and run `tally keys set amp`. | **implemented** (limits). Amp is not installed on this Mac, so it's verified with fixtures only. The secrets.json key format is best-effort. **No local token logs**: Amp keeps threads server-side, and the web cookie path is unnecessary. |
| `factory` | Droid (Factory) | Logs: `~/.factory/sessions/<proj>/<session>.settings.json` `tokenUsage` (cumulative per session). There's one event per session at the last `.jsonl` timestamp, and cwd comes from `session_start`. Limits: API key or pasted cookie. `GET {api,app}.factory.ai/api/app/auth/me` → `api/billing/limits` (token-rate-limits: `session`/`weekly`/`monthly`, `core_*`, extra-usage `credits`). Otherwise `api/organization/subscription/usage` (`monthly` standard / `monthly_premium` tokens). | local_logs, api_key | Limits: `tally keys set factory` with a Factory API key (`fk-…`, app.factory.ai → Settings → API keys), or `FACTORY_API_KEY`, or `~/.factory/.env`. You can also paste the `Cookie` header from app.factory.ai. | **partial**. Logs are per-session totals: a session's whole total moves to the hour of its last activity. Droid's own login (`auth.v2.loginkeychain`) is encrypted with a Keychain key → not read. |
| `kilo` | Kilo | Logs: `~/.local/share/kilo/kilo.db` (same OpenCode-fork schema, `KILO_DB`). Limits: `GET https://app.kilo.ai/api/trpc/user.getCreditBlocks,kiloPass.getState,user.getAutoTopUpPaymentMethod?batch=1` → `credits` (used/total USD) and `monthly` (Kilo Pass USD, reset). The plan comes from the tier (Starter $19 / Pro $49 / Expert $199). | local_logs, local_auth, api_key | Nothing after `kilo auth login` (`~/.local/share/kilo/auth.json` `kilo.access`, or a `kilo` row in the DB credential table). Otherwise use `KILO_API_KEY` / `tally keys set kilo`. Option `organization_id` sends `X-KILOCODE-ORGANIZATIONID`. | **implemented**. Verified: local totals match `session` table sums exactly. |
| `kiro` | Kiro | Limits: kiro-cli state DB (`~/Library/Application Support/kiro-cli/data.sqlite3`, Linux `~/.local/share/kiro-cli/…`, `KIRO_DATA_DIR`). `auth_kv` `kirocli:odic:token` (or `kirocli:social:token`) plus `state` `api.codewhisperer.profile` ARN → `POST codewhisperer.us-east-1` / `q.eu-central-1` `GetUsageLimits` → `monthly` credits (plan-only usage) and `overage` (when enabled). | local_auth | Nothing. Run `kiro-cli login`. | **implemented**. kiro-cli is not installed here, so it's verified with fixtures only. The expired token isn't refreshed. CodexBar's `kiro-cli chat /usage` scrape is not used: it is slow and creates sessions. Bonus credits are not reported. |
| `xkiro` | xKiro | `GET https://api.xkiro.com/v1/usage` → `daily` free tokens (used/limit, reset 00:00 UTC). | api_key | `tally keys set xkiro` or `XKIRO_API_KEY` | **implemented** (fixtures only). DefaultOn=false. |
| `qoder` | Qoder | `GET https://qoder.com/api/v2/me/usages/big_model_credits` (or qoder.com.cn) → `monthly` big-model credits (total + shared quota merged, `nextResetAt`). | api_key (manual cookie) | Sign in at qoder.com/account/usage, DevTools → Network → copy the request's `Cookie` header, or "Copy as cURL". Run `tally keys set qoder` (or set `QODER_COOKIE`). For China, paste a cURL capture containing `qoder.com.cn`, or set option `site=cn`. | **manual-credential**. CodexBar only uses browser cookies here; Qoder has no local CLI credential. |
| `copilot` | GitHub Copilot | Logs: Copilot CLI `~/.copilot/session-store.db` `assistant_usage_events` (one row per call, cwd from `sessions`). For sessions not in the store, it reads `~/.copilot/session-state/<id>/events.jsonl` `assistant.usage` events, with the last `session.shutdown.modelMetrics` as a fallback (`COPILOT_HOME`). Limits: `GET api.github.com/copilot_internal/user` → `premium` / `chat` (% used, used/entitlement requests, `quota_reset_date`), with free-plan `monthly_quotas`/`limited_user_quotas` as a fallback. Account = `/user` login; plan = `copilot_plan`. | local_logs, local_auth, api_key | The token is found automatically from Copilot editor plugins (`~/.config/github-copilot/{apps,hosts}.json`), gh `hosts.yml` (file storage), or the Copilot CLI plaintext config. You can also set `COPILOT_GITHUB_TOKEN`/`GH_TOKEN`/`GITHUB_TOKEN` or run `tally keys set copilot` (e.g. paste `gh auth token` output). `gh auth token` runs automatically only in an interactive `tally sync`. Option `enterprise_host`. | **implemented**. Token-count semantics (prompt includes cache reads; completion includes reasoning) follow OpenAI/Copilot API conventions. They are unverified against real CLI usage rows, since this Mac's store had none. |

## Validation on this Mac (read-only, aggregates only)

`go test -tags realdata -v ./internal/providers/cliagentkit/internal/realcheck/`

- opencode: 635 events, 13 models, 9 projects. Tokens match the `session_v2` totals (±0.2%; the
  difference is the 90-day window).
- kilo: 178 events. Tokens and recorded cost equal the `session` table sums exactly.
- pi: 12,679 events, 33 models, 46 projects, no duplicate keys.
- gemini: detected. The access token is expired, so quota and the account snapshot are skipped
  (by design); there are no chat recordings.
- factory / copilot: detected; their sessions contain zero tokens.
- uraioncode: 68 events (58 ChatGPT, 10 local oMLX) in 3 projects; tokens equal the `usage` table sums exactly.
  ChatGPT limits skipped because the Codex CLI is signed in.
- opencodego / amp / kiro / xkiro / qoder: not detected (not installed or not configured).

## Build / test

```sh
cd agent
P="./internal/providers/cliagentkit/... ./internal/providers/gemini/ ./internal/providers/opencode/ ./internal/providers/opencodego/ ./internal/providers/pi/ ./internal/providers/amp/ ./internal/providers/factory/ ./internal/providers/kilo/ ./internal/providers/kiro/ ./internal/providers/xkiro/ ./internal/providers/qoder/ ./internal/providers/copilot/ ./internal/providers/uraioncode/"
go build $P && go vet $P && go test $P
```
