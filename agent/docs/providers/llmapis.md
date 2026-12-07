# LLM API platforms (apikit providers)

25 providers ported from CodexBar (`references/CodexBar/Sources/CodexBarCore/Providers/<Name>/`
and the bundled plugins in `Resources/Plugins/<id>.js`). Code: `agent/internal/providers/<id>/`,
shared helpers in `agent/internal/providers/apikit/` (test helpers in `apikit/apitest`), blank
imports in `agent/internal/providers/all/llmapis.go`.

All are `Kind = api_key` (Grok and Nous also `local_auth`): the credential is stored with
`tally keys set <id>` or read from the env vars listed (config first, then env, resolved by the
runtime). `Detect` = credential present (no network probing). Extra settings go in
`config.json → providers.<id>.options` or the env vars shown. Where CodexBar only reads a browser
cookie/session, Tally takes the **manual** value CodexBar also accepts (a pasted `Cookie:` header or
session token) via `tally keys set <id>` — Tally never reads browser cookies.

## Data conventions

| Data | How it is reported |
|---|---|
| Plan quota window | `Limit{window: session (5-hour) / weekly / monthly / daily / …, used_percent, used?, limit?, unit, resets_at}` |
| Remaining balance (no known total) | `Limit{window:"credits", used:null, limit:<remaining>, unit:"usd"}` — `used=null` + `limit` = balance left |
| Credits with a known total | `Limit{window:"credits", used, limit, unit:"usd"}` (e.g. OpenRouter purchased vs used) |
| Non-USD money (CNY on DeepSeek/Moonshot China/z.ai CN/MiMo, EUR on Mistral) | converted with a fixed approximate rate table (`apikit.ToUSD`: CNY 0.14, EUR 1.08, …); the native amount stays in the limit label |
| Spend / usage history | `UsageEvent`s per (model, hour), `Result.Replace=true` (absolute bucket totals). Daily rows are booked at 00:00 UTC of the day; period-to-date totals at the period's first hour |
| Unsplit token totals | booked as `input_tokens` |
| Account | email / org / user id / team / slug when available (`core.AccountKey`); else the hashed key labelled `key …abcd`. Cookie-only providers without identity use `account_key=""` (server "unknown account" row). Keys/cookies never leave the machine |
| Billing mode | `api` for pay-as-you-go platforms, `subscription` for coding/consumer plans (plan price set only where published: SuperGrok $30 / Heavy $300, Perplexity Pro $20 / Max $200, Sakana from its billing page) |

## Providers

| id | Name | Data source (endpoints) | Credential (`tally keys set <id>` / env) | Extra settings | Billing | Status |
|---|---|---|---|---|---|---|
| openrouter | OpenRouter | `GET /api/v1/credits` (credits used/total), `GET /api/v1/key` (key spend cap + reset), `GET /api/v1/activity` (+`?date=`) per-model daily tokens/requests/spend for the last 30 completed UTC days | API key or Management key — `OPENROUTER_API_KEY` | `management_key` / `OPENROUTER_MANAGEMENT_API_KEY` (enables activity with a regular key), `base_url` / `OPENROUTER_API_URL`, `OPENROUTER_X_TITLE`, `OPENROUTER_HTTP_REFERER` | api | implemented (without a management key: today's key spend `usage_daily` as one aggregate bucket; once activity covers that day the aggregate is zeroed so it is never counted next to the per-model rows) |
| deepseek | DeepSeek | `GET api.deepseek.com/user/balance`; with a Platform token: `GET platform.deepseek.com/api/v0/usage/by_api_key/{amount,cost}` (per-model daily cache-hit/miss/output tokens, requests, cost; last 30 UTC days) | `DEEPSEEK_API_KEY`, `DEEPSEEK_KEY` | `platform_token` / `DEEPSEEK_PLATFORM_TOKEN`, `DEEPSEEK_USER_TOKEN` (the `userToken` from platform.deepseek.com localStorage; usage works without an API key) | api | implemented |
| moonshot | Moonshot / Kimi Open Platform | `GET /v1/users/me/balance` on api.moonshot.ai (USD) or api.moonshot.cn (CNY) | `MOONSHOT_API_KEY`, `MOONSHOT_KEY` | `region` / `MOONSHOT_REGION` = international \| china | api | implemented (balance only — CodexBar has no usage endpoint) |
| kimi | Kimi Code | `GET api.kimi.com/coding/v1/usages` (china) or `api.kimi.ai/coding/v1/usages` (international): ratio pools `limit_5h` / `limit_7d` / `limit_month_total`, legacy weekly count + 5-hour limit | Kimi Code console API key — `KIMI_CODE_API_KEY` | `region` = china (default) \| international; `base_url` / `KIMI_CODE_BASE_URL` | subscription (plan from membership level: Adagio…Allegro) | implemented (CodexBar's CLI-credential, Desktop and browser-cookie paths not ported) |
| xai | xAI API | Management API: `GET /v1/billing/teams/{team}/prepaid/balance`, `GET …/postpaid/invoice/preview`, `POST …/usage` (daily USD, 30 days) | Management key (Console → Settings → Management Keys) — `XAI_MANAGEMENT_API_KEY` | **required** `team_id` / `XAI_TEAM_ID` | api | implemented (daily spend is not split by model — booked with model `""`) |
| grok | Grok (SuperGrok / Grok Build) | `GET cli-chat-proxy.grok.com/v1/billing?format=credits` (credit usage %, period, prepaid balance) + `GET …/v1/settings` (plan tier) | bearer from `~/.grok/auth.json` (`grok login`, read-only, expiry honoured), or pasted SuperGrok bearer — `GROK_OAUTH_TOKEN` | `grok_home` / `GROK_HOME` | subscription | implemented. **Token usage** comes from the Grok CLI session store `~/.grok/sessions/<cwd>/<session>/`: each `turn_completed` update in `updates.jsonl` (fallback `usage.json` turns) becomes one `local_log` event per model at the turn's end time. `inputTokens` is the full prompt, so input = input − cache read − cache creation; reasoning is split out of output; cost = `costUsdTicks` / 1e10 (else list price). Subagent sessions that finished before the parent turn that launched them ended are already in that turn and are skipped; background subagents are counted from their own session. ACP `grok agent stdio`, grok.com gRPC and cookie paths are not ported |
| groq | Groq | Stytch `POST api.stytchb2b.groq.com/sdk/v1/b2b/sessions/authenticate` (session → JWT), then `GET api.groq.com/platform/v1/organizations/{org}/activity` (per-model daily cost, cached/uncached/generated tokens, requests; 30 days) | console `stytch_session` cookie value (or full Cookie header) — `GROQ_SESSION_TOKEN` | `GROQ_SESSION_JWT` (short-lived JWT), `GROQ_STYTCH_PUBLIC_TOKEN`, `GROQ_STYTCH_URL`, `GROQ_API_URL` | api | manual-credential (`GROQ_API_KEY`/`gsk_…` keys are deliberately ignored: they only reach the Enterprise Prometheus endpoint, which has no usage) |
| mistral | Mistral | `GET admin.mistral.ai/api/billing/v2/usage?month&year` (per-model daily tokens; cost = billed units × the response's price table, EUR→USD), `GET /api/billing/credits` | pasted admin.mistral.ai `Cookie:` header (must contain `ory_session_*`; `csrftoken` sent as `X-CSRFTOKEN`) — no env var (CodexBar has none) | — | api | manual-credential (subscription allowance page + console Vibe usage not ported) |
| fireworks | Fireworks AI | `GET api.fireworks.ai/v1/accounts` (slug discovery), `GET /v1/accounts/{slug}/billing/summary?startTime&endTime` for yesterday and today (UTC) | `FIREWORKS_API_KEY`, `FIREWORKS_KEY` | `account_slug` / `FIREWORKS_ACCOUNT_SLUG` (needed when the key sees several accounts) | api | implemented (daily totals, not split by model) |
| deepinfra | DeepInfra | `GET api.deepinfra.com/payment/checklist?compute_owed=true` (balance/owed, cycle limit), `GET /payment/usage?from=current` (month-to-date spend, booked at month start) | `DEEPINFRA_API_KEY`, `DEEPINFRA_TOKEN` | — | api | implemented |
| perplexity | Perplexity | `GET www.perplexity.ai/rest/billing/credits` → recurring (monthly), bonus and purchased API credits, balance | `__Secure-authjs.session-token` value or Cookie header — `PERPLEXITY_SESSION_TOKEN`, `PERPLEXITY_COOKIE` | — | subscription (Pro/Max inferred from recurring grant) or api | manual-credential |
| venice | Venice | `GET api.venice.ai/api/v1/billing/balance` (USD balance, DIEM balance / epoch allocation) | `VENICE_API_KEY`, `VENICE_KEY` | — | api | implemented |
| zai | z.ai / GLM Coding Plan | `GET /api/monitor/usage/quota/limit` (5-hour + weekly token/credit windows, MCP monthly), `GET /api/monitor/usage/model-usage` (hourly per-model tokens since yesterday, API-equivalent cost via `pricing.CostAt`); BigModel CN only: `GET www.bigmodel.cn/api/biz/account/query-customer-account-report` (balance) | `Z_AI_API_KEY`, `BIGMODEL_API_KEY`, `ZHIPU_API_KEY`, `ZHIPUAI_API_KEY`, `GLM_API_KEY` | `region` / `Z_AI_REGION` = global \| bigmodel-cn; team: `Z_AI_USAGE_SCOPE=team` + `Z_AI_ORGANIZATION` + `Z_AI_PROJECT`; endpoint overrides `Z_AI_QUOTA_ENDPOINT`, `Z_AI_MODEL_USAGE_ENDPOINT`, `Z_AI_BALANCE_ENDPOINT` | subscription | implemented (model-usage timestamps interpreted in local time, as CodexBar does) |
| minimax | MiniMax | `GET api.minimax.io/v1/token_plan/remains`, fallback `/v1/api/openplatform/coding_plan/remains`; China host `api.minimaxi.com` retried when the global host rejects the key | Coding/Token Plan key — `MINIMAX_CODING_API_KEY`, `MINIMAX_API_KEY` | `region` / `MINIMAX_REGION` = global \| cn | subscription | implemented (web-session/cookie path and billing history not ported) |
| alibaba | Alibaba Coding Plan | `POST {modelstudio.console.alibabacloud.com \| bailian.console.aliyun.com}/data/api.json?action=zeldaEasy.broadscope-bailian.codingPlan.queryCodingPlanInstanceInfoV2` (5-hour / weekly / monthly quota) | `ALIBABA_CODING_PLAN_API_KEY`, `ALIBABA_QWEN_API_KEY`, `DASHSCOPE_API_KEY` | `region` / `ALIBABA_CODING_PLAN_REGION` = intl \| cn; `quota_url` / `ALIBABA_CODING_PLAN_QUOTA_URL` | subscription | implemented (API-key mode; some China accounts get `ConsoleNeedLogin` — CodexBar's known limitation, reported as an error; console-cookie mode and the separate Token Plan provider not ported) |
| qwencloud | Qwen Cloud | home.qwencloud.com: `GET /tool/user/info.json` (sec_token), `POST /data/api.json` `ea-service/LoadHumanInfo` + `BssOpenAPI-V3/GetSeatSubscriptionSummary` (Team credit pool) | console Cookie header — `QWEN_CLOUD_COOKIE` | — | subscription | partial / manual-credential (Team Token Plan only; Individual plan windows need the sfm_bailian cornerstone gateway — not ported) |
| stepfun | StepFun | `POST platform.stepfun.com/api/step.openapi.devcenter.Dashboard/QueryStepPlanRateLimit` (5-hour + weekly or credit pool) + `…/GetStepPlanStatus` (plan) | console `Oasis-Token` — `STEPFUN_TOKEN` | — | subscription | manual-credential (username/password login flow not ported: Tally doesn't store passwords) |
| doubao | Doubao (Volcengine Ark) | Volcengine OpenAPI, V4-signed: `POST open.volcengineapi.com/?Action=GetCodingPlanUsage&Version=2024-01-01` (Coding Plan 5-hour/weekly/monthly) + `?Action=GetAFPUsage` (Agent Plan) | `"AccessKeyID:SecretAccessKey"`, or `VOLCENGINE_ACCESS_KEY_ID` + `VOLCENGINE_SECRET_ACCESS_KEY` (also `VOLC_ACCESSKEY`/`VOLC_SECRETKEY`, `DOUBAO_ACCESS_KEY_ID`/`DOUBAO_SECRET_ACCESS_KEY`) | `region` / `VOLCENGINE_REGION` (default cn-beijing) | subscription | implemented (AK/SK path; Ark API-key probe skipped — it sends a billable chat completion; `arkcli` path skipped — subprocess) |
| longcat | LongCat | longcat.chat: `GET /api/v1/user-current`, `POST /api/pay/quota/metering/token-packs/summary`, `GET /api/lc-platform/v1/tokenUsage`, `GET /api/lc-platform/v1/pending-fuel-packages` | console Cookie header — `LONGCAT_MANUAL_COOKIE` | — | unknown | manual-credential (LongCat's public API has no usage endpoint) |
| mimo | Xiaomi MiMo | platform.xiaomimimo.com: `GET /api/v1/balance`, `/api/v1/tokenPlan/detail`, `/api/v1/tokenPlan/usage` | console Cookie header with `api-platform_serviceToken` + `userId` — no env var (CodexBar has none) | `api_url` / `MIMO_API_URL` | api (subscription when a token plan is active) | manual-credential (local `mimo-usage.json` fallback not ported) |
| chutes | Chutes | `GET api.chutes.ai/users/me/subscription_usage`, fallback `GET /users/me/quotas` + `/users/me/quota_usage/{chute_id}` (rolling 4-hour + monthly windows) | `CHUTES_API_KEY` | `base_url` / `CHUTES_API_URL` | subscription | implemented |
| synthetic | Synthetic | `GET api.synthetic.new/v2/quotas` (rolling 5-hour, weekly token/credit limit, search hourly; generic quota fallback) | `SYNTHETIC_API_KEY` | — | subscription | implemented |
| sakana | Sakana AI | HTML scrape of `console.sakana.ai/billing` (5-hour + weekly % used, reset, plan/price) and `?tab=payAsYouGo` (credit balance) | console Cookie header — `SAKANA_COOKIE` | — | subscription | manual-credential |
| nous | Nous Portal | `GET portal.nousresearch.com/api/oauth/account` (subscription credits, top-up, total usable) | Hermes Agent login `~/.hermes/auth.json` / `~/.hermes/shared/nous_auth.json` (read-only, never refreshed; untrusted `portal_base_url` hosts ignored), or `NOUS_PORTAL_ACCESS_TOKEN` | `HERMES_HOME`, `NOUS_PORTAL_BASE_URL` | subscription | implemented |
| ollama | Ollama Cloud | `GET ollama.com/api/balance` (purchased credit balance, monthly included credits) | `OLLAMA_API_KEY`, `OLLAMA_KEY` | — | subscription when included credits exist | implemented (a local Ollama server on localhost:11434 has no cost/quota data, so it is not tracked) |

## Setup quick reference

```sh
tally keys set openrouter        # paste API or Management key
tally keys set deepseek          # API key; for usage history also export DEEPSEEK_PLATFORM_TOKEN=<userToken>
tally keys set xai               # Management key; plus providers.xai.options.team_id (or XAI_TEAM_ID)
tally keys set doubao            # AccessKeyID:SecretAccessKey
tally keys set groq              # stytch_session cookie value from console.groq.com (DevTools → Application → Cookies)
tally keys set mistral           # full Cookie header from an admin.mistral.ai request (DevTools → Network)
```

Cookie/session values expire (Groq ~30 days, others vary); when a sync reports "session expired",
copy a fresh value. Grok and Nous need no setup when `grok login` / Hermes Agent are signed in.

## Tests

`go test ./internal/providers/apikit/... ./internal/providers/{openrouter,deepseek,...}/` — every
provider has httptest fixtures adapted from CodexBar's tests/plugins; `apitest.Server.Env` routes
the providers' real production URLs to the test server (the original host is visible as
`X-Orig-Host`), and each package's `TestMain` unsets its provider env vars so real credentials on a
dev machine never leak into tests.
