# AI APIs, gateways & misc services (gatewaykit providers)

39 providers ported from CodexBar's bundled plugins
(`references/CodexBar/Sources/CodexBarCore/Resources/Plugins/<id>.{ts,js}` and
`Providers/Wayfinder/*.swift`). Code: `agent/internal/providers/<id>/`, shared helpers in
`agent/internal/providers/gatewaykit/` (test helpers in `gatewaykit/gktest`), blank imports in
`agent/internal/providers/all/gateways.go`.

All are `Kind = api_key`: the credential is stored with `tally keys set <id>` (or read from the
env vars listed — config first, then env). `Detect` = credential present (no network probing).
Extra per-provider settings go in `config.json → providers.<id>.options` (or the env vars shown).
Every provider also honours `options.base_url` (API host override; required for self-hosted
gateways). Because the override receives the credential, vendor (SaaS) providers only accept
an https host on the vendor's own domain (e.g. `*.vercel.sh` for vercel) or an exact loopback
host (`127.0.0.1`, `localhost`, `::1` — local proxies); anything else fails the provider before
any request. Self-hosted providers (litellm, llmproxy, bifrost, sub2api, aixy, llmman,
wayfinder) accept any http(s) URL: it is the user's own server.

## Data conventions

| Data | How it is reported |
|---|---|
| Quota window (used/limit) | `Limit{window, used, limit, used_percent, unit, resets_at}` |
| Percent-only window | `Limit{used_percent, unit:"percent"}` |
| **Remaining balance** (no known total) | `Limit{window:"credits", used:null, limit:<remaining>, unit:"usd"/"credits"}` — **`used=null` + `limit` set means "balance left"** |
| Counter with no limit (rolling/lifetime spend, totals) | `Limit{used:<value>, limit:null}` (e.g. `spend_30d`, `lifetime_spend`) |
| Spend / usage totals | `UsageEvent`s aggregated per (model, hour), `Result.Replace=true` (absolute bucket totals). Period-to-date totals (month-to-date, billing-period-to-date, today) are booked at the period's first hour (UTC), so each sync overwrites the same bucket. Rolling windows (last 7/30 days) can't be bucketed and are reported as counter limits instead. |
| Unsplit token totals | booked as `input_tokens` |
| Account | email/org/user/workspace id when the API returns one (`core.AccountKey(...)`); otherwise the hashed key with label `API key …abcd` (last 4 chars). Browser-session providers use one stable account per provider (`<Name> (browser session)`). Keys/cookies are never sent. |

## Providers

| id | Name | Data source (endpoints) | Credential env var(s) | Extra settings | Billing | Status |
|---|---|---|---|---|---|---|
| abacus | Abacus AI | `apps.abacus.ai/api/_getOrganizationComputePoints`, `POST /api/_getBillingInfo` → `monthly` compute-point window | — (cookie) | — | subscription | manual-credential: paste apps.abacus.ai Cookie header |
| abliteration | abliteration.ai | `api.abliteration.ai/v1/credits` → `credits` used/total | `ABLITERATION_API_KEY` | — | api | implemented |
| aerostack | Aerostack | `api.aerostack.dev/api/billing/usage` → `monthly` AI-token window, tier | `AEROSTACK_TOKEN` (account JWT) | — | subscription | implemented |
| aiand | ai& | `api.aiand.com/logs?range=30days` (paged) → per-request tokens + cost → hourly events per model | `AIAND_API_KEY` | — | api | implemented (non-USD costs recorded as tokens/requests only) |
| aixy | Aixy | `{base}/v1/usage` (`key.usage`) → one window per applicable budget, `spend_7d` counter | `AIXY_API_KEY` | `AIXY_BASE_URL` / `options.base_url` (default `https://api.aixy-gateway.com`) | api | implemented |
| atlascloud | Atlas Cloud | `api.atlascloud.ai/public/v1/balance` → `credits` balance | `ATLASCLOUD_API_KEY` | — | api | implemented |
| bifrost | Bifrost | `{base}/api/governance/virtual-keys/quota` (header `x-bf-vk`) → budget windows (`hourly`/`daily`/`weekly`/`monthly` or `budget_<id>`, provider/model scoped `provider_N_budget_<id>`), `tokens_N`/`requests_N` rate-limit windows | `BIFROST_API_KEY` (virtual key) | `BIFROST_BASE_URL` / `options.base_url` (required) | api | implemented |
| chatbox | Chatbox AI | `api.chatboxai.app/api/license/detail/realtime` → `monthly` plan tokens, `topup`, `images`, `quota` | `CHATBOX_LICENSE_KEY` | — | subscription | implemented |
| clawrouter | ClawRouter | `{base}/v1/usage` → `monthly` budget window; month-to-date requests/tokens/cost event | `CLAWROUTER_API_KEY` | `CLAWROUTER_BASE_URL` (default `https://clawrouter.openclaw.ai`) | api | implemented |
| cosmic | Cosmic AI | `dapi.cosmicjs.com/v3/projects/usage?project_id=` → `input_tokens` / `output_tokens` allowance windows | `COSMIC_TOKEN` | `COSMIC_PROJECT_ID` / `options.project_id` (required) | subscription | implemented |
| deepgram | Deepgram | `api.deepgram.com/v1/projects`, `/projects/{id}/usage/breakdown?start=<month start>&end=<today>` → month-to-date requests + tokens event | `DEEPGRAM_API_KEY` (`Token` auth) | `DEEPGRAM_PROJECT_ID` / `options.project_id`; `DEEPGRAM_API_URL` | api | implemented (adds documented start/end params so the total is month-to-date; audio hours not mapped) |
| elevenlabs | ElevenLabs | `api.elevenlabs.io/v1/user/subscription` → `monthly` character credits (resets), `voice_slots`, `professional_voices` | `ELEVENLABS_API_KEY`, `XI_API_KEY` | `ELEVENLABS_API_URL` | subscription (free tier → free) | implemented |
| exa | Exa | `admin-api.exa.ai/team-management/api-keys/{id}/usage` (current UTC month) → month-to-date spend event | `EXA_SERVICE_KEY` (Team Management service key) | `EXA_API_KEY_ID` / `options.api_key_id` (required) | api | implemented |
| fal | fal | `api.fal.ai/v1/account/billing?expand=credits` (`Key` auth) → `credits` balance, username | `FAL_KEY` | — | api | implemented |
| flora | FLORA | `app.flora.ai/api/v1/workspaces/{ws}/usage` → `credits` balance; month-to-date spend + runs event | `FLORA_API_KEY` | `FLORA_WORKSPACE_ID` / `options.workspace_id` (`ws_…`, required) | api | implemented |
| futureagi | Future AGI | `api.futureagi.com/usage/v2/usage-overview/` → one window per meter with a free allowance; billing-period estimated-cost event | `FI_API_KEY` | `FI_SECRET_KEY` / `options.secret_key`, or key stored as `<api_key>:<secret_key>` | api | implemented |
| huggingface | Hugging Face | `huggingface.co/api/whoami-v2`, `/api/settings/billing/usage-v2` → month-to-date billable Inference Providers spend event, `monthly` spending-limit + `included` windows; `/api/spaces/zero-gpu/quota` → `zerogpu` | `HF_TOKEN`, `HUGGING_FACE_HUB_TOKEN`, or `hf auth login` token file (`HF_TOKEN_PATH`, `$HF_HOME/token`, `~/.cache/huggingface/token`) | — | api | partial: cookie-only prepaid wallet scrape not ported |
| langdock | Langdock | `app.langdock.com/api/trpc/usageSettings.getPersonalUsage` → `session` (5h) / `weekly` percent | — (cookie, needs `auth_token`) | — | subscription | manual-credential: paste app.langdock.com Cookie header |
| linkup | Linkup | `api.linkup.so/v1/credits/balance` → `credits` balance | `LINKUP_API_KEY` | — | api | implemented |
| litellm | LiteLLM | `{base}/key/info` → `/user/info` (personal `budget` + `team_budget`) or `/team/info`; `/user/daily/activity` (30 d) → per-day per-model tokens/requests/spend events; fallback `/key/spend/report` → `/user/spend/report` month-to-date spend | `LITELLM_API_KEY` | `LITELLM_BASE_URL` / `options.base_url` (required) | api | implemented (model activity always fetched, best effort; CodexBar gates it behind a toggle) |
| lithosai | LithosAI | `console.lithosai.cloud/api/me`, `/api/billing` → `credits` balance; `/api/billing/spend` → daily spend events | — (cookie: `__Host-console_session`, `__Host-console_csrf`) | — | api | manual-credential: paste console Cookie header (CSRF echoed automatically) |
| llmman | llmman | `{host}/llmman/node` → `memory` window (loaded model bytes / memory) | `LLMMAN_API_KEY` (optional) | `LLMMAN_HOST` / `options.base_url` (default `http://127.0.0.1:17434`) | free | implemented (local daemon; enabled when host or key configured) |
| llmproxy | LLM Proxy | `{base}/v1/quota-stats` → `quota` (most-used quota group), `requests_total`/`tokens_total`/`approx_spend` counters | `LLM_PROXY_API_KEY` | `LLM_PROXY_BASE_URL` / `options.base_url` (required) | api | partial: counters are cumulative since proxy start (no time range), so no hour buckets |
| munito | Munito | `api.munito.ai/admin/v1/limits` + `/organization` → `daily` / `monthly` spend windows; month-to-date spend event | `MUNITO_API_KEY`, `MUNITO_ADMIN_KEY` | — | api | implemented |
| neuralwatt | Neuralwatt | `api.neuralwatt.com/v1/quota` → `credits` balance, `monthly` kWh window, `key_allowance`; current-month cost/requests/tokens event | `NEURALWATT_API_KEY` | `NEURALWATT_API_URL` | subscription if plan, else api | implemented |
| parallel | Parallel | `POST platform.parallel.ai/api/rpc/billing/payments/refresh-balance` → `credits` balance | — (cookie) | — | api | manual-credential: paste platform.parallel.ai Cookie header |
| poe | Poe | `api.poe.com/usage/current_balance` → `credits` (points); `/usage/points_history` (≤5×100 rows, 30 d) → hourly per-bot request/cost events | `POE_API_KEY` | — | api | implemented |
| replicate | Replicate | `replicate.com/account/billing` (React props → account) → `/api/{users,organizations}/{name}/invoices` current monthly-usage invoice → month-to-date spend event; `/unused-credit` → `credits` | — (cookie) | — | api | manual-credential: paste replicate.com Cookie header |
| sailresearch | Sail Research | `api.sailresearch.com/v2/usage/summary?range=30d` → `credits` balance, `spend_30d` counter | `SAIL_API_KEY` | — | api | implemented (rolling 30-day spend is not bucketed) |
| sofya | Sofya | `sofya.co/v1/auth/me` → `credits`, `plan_credits` (free-tier reset), `purchased_credits` | `SOFYA_API_KEY` | — | api | implemented |
| soniox | Soniox | `api.soniox.com/v1/organization/balance` + `/usage/monthly` → `monthly` budget window, prepaid `credits`, month-to-date spend event | `SONIOX_ORG_API_KEY` (organization key) | — | api | implemented |
| sub2api | sub2api | `{base}/v1/usage?days=30&timezone=UTC` → `daily`/`weekly`/`monthly` subscription windows or `quota`, `rate_<window>` limits, `credits` balance; today's requests/tokens/cost event | `SUB2API_API_KEY` | `SUB2API_BASE_URL` / `options.base_url` (required) | subscription if subscription object, else api | implemented |
| tavily | Tavily | `api.tavily.com/usage` → `monthly` plan credits, `key`, `paygo` windows | `TAVILY_API_KEY` | — | api | implemented (endpoint allows 10 req / 10 min) |
| tinyapi | TinyApi | `tinyapi.rest/api/user/credits` → `credits` balance | — (cookie) | — | api | manual-credential: paste tinyapi.rest Cookie header |
| typesafe | TypeSafe | `console.typesafe.ai/settings/billing`: discovers the `getBillingOverviewResult` Next.js server-action id from page JS chunks, then `POST` with `Next-Action` → `credits` balance + `cycle_spend` counter | — (cookie) | — | api | manual-credential: paste console.typesafe.ai Cookie header (fragile: depends on Next.js build) |
| vercel | Vercel AI Gateway | `ai-gateway.vercel.sh/v1/credits` → `credits` balance + `lifetime_spend`; optional personal budget via `api.vercel.com/v2/user` + `/ai-gateway/budgets/list` → `daily`/`weekly`/`monthly`/`budget` window | `AI_GATEWAY_API_KEY` | `VERCEL_ACCESS_TOKEN` + `VERCEL_TEAM_ID` (or `options.access_token` / `options.team_id`) for the budget | api | implemented |
| wayfinder | Wayfinder | `{base}/healthz`, `/router/models`, `/v1/savings?period=30d` → `requests_30d`, `tokens_30d`, `spend_30d` (realized vs baseline), `saved_30d` counters | — (no key) | `WAYFINDER_GATEWAY_URL` / `options.base_url` (default `http://127.0.0.1:8088`; setting it enables the provider) | free | partial: API returns only rolling 30-day totals (no hour buckets); `/metrics` decision latency not ported |
| xapi | X API | `console.x.com/api/me` → `/api/accounts/{id}/credits` → `credits` (purchased + free) | — (cookie: `auth_token`, `ct0`) | — | api | manual-credential: paste console.x.com Cookie header (`ct0` echoed as `X-CSRF-Token`) |
| zenmux | ZenMux | `zenmux.ai/api/v1/management/subscription/detail` → `session` (5 h) / `weekly` (7 d) flow windows, plan; `/payg/balance` → `credits` | `ZENMUX_MANAGEMENT_API_KEY` (Management key, not an inference key) | — | subscription | implemented (PAYG balance always attempted, best effort) |

### Manual-cookie setup (abacus, langdock, lithosai, parallel, replicate, tinyapi, typesafe, xapi)

Tally never reads browser cookie stores. Sign in to the site, open DevTools → Network, pick any
request to that host, copy the `Cookie` request header value and run `tally keys set <id>`
(a leading `Cookie:` is stripped). The value lives only in the 0600 agent config and expires
with the browser session; Collect returns a "session expired — paste a fresh Cookie header"
error when it does.

## Build / test

```sh
cd agent
go build ./internal/providers/gatewaykit/... ./internal/providers/{abacus,abliteration,aerostack,aiand,aixy,atlascloud,bifrost,chatbox,clawrouter,cosmic,deepgram,elevenlabs,exa,fal,flora,futureagi,huggingface,langdock,linkup,litellm,lithosai,llmman,llmproxy,munito,neuralwatt,parallel,poe,replicate,sailresearch,sofya,soniox,sub2api,tavily,tinyapi,typesafe,vercel,wayfinder,xapi,zenmux}/...
go test  ./internal/providers/gatewaykit/... ./internal/providers/{…same list…}/...
```

`gatewaykit/registry_test.go` checks all 39 ids register with complete `Info` and that `Detect`
is false without credentials; each provider has an httptest fixture test.
