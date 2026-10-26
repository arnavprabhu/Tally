# OpenAI-family & cloud LLM platform providers

Packages: `agent/internal/providers/{codex,openai,azureopenai,bedrock,vertexai}` (registered via
`agent/internal/providers/all/openai.go`).

| Provider id | Name | Data source | Kind | Setup | Status |
|---|---|---|---|---|---|
| `codex` | Codex | Local rollout logs `~/.codex/sessions/**/rollout-*.jsonl` + `~/.codex/archived_sessions/*.jsonl` (or `$CODEX_HOME`, option `codex_home`). Plan limits: `GET https://chatgpt.com/backend-api/wham/usage` with the access token from `~/.codex/auth.json` (read-only, never refreshed; honours `chatgpt_base_url` in `config.toml`), falling back to the newest `rate_limits` block in the logs. Account from the `auth.json` id_token claims. | `local_logs`, `local_auth` | None. On by default when `~/.codex` exists. Option `usage_api=false` disables the HTTP call. | **implemented** |
| `openai` | OpenAI API | `GET /v1/organization/costs` (daily, `group_by=line_item`) → `billing_api`. `GET /v1/organization/usage/completions` (daily, `group_by=model`) → `provider_api` tokens with API-equivalent cost. `Replace=true`. | `api_key` | `tally keys set openai` with an **Admin** key (`sk-admin-…`), or env `OPENAI_ADMIN_KEY`. Optional: `project_id` (or `OPENAI_PROJECT_ID`), `org_name` (label), `org_id` (stable account id), `lookback_days` (3), `min_interval_minutes` (15). | **implemented** (untested against the live API: there is no admin key on this machine) |
| `azureopenai` | Azure OpenAI | Azure Cost Management Query API (`ActualCost`, daily, grouped by ServiceName + Meter, filtered with `(?i)openai\|cognitive\|foundry`) → `billing_api`. Uses a service principal (client-credentials token, kept in memory). | `api_key` | Service principal with **Cost Management Reader**: `tally keys set azureopenai` (client secret) or `AZURE_CLIENT_SECRET`, plus `tenant_id`/`AZURE_TENANT_ID`, `client_id`/`AZURE_CLIENT_ID`, `subscription_id`/`AZURE_SUBSCRIPTION_ID` (or `scope`). Optional: `service_filter`, `interval_hours` (4), `label`. | **partial**: billed cost only. No per-deployment token counts (Azure Monitor needs resource ids). Non-USD billing currencies are skipped. CodexBar only sends a billable validation probe here, so Tally does not copy that. |
| `bedrock` | AWS Bedrock | Cost Explorer `GetCostAndUsage` (daily, grouped by SERVICE, keeps services containing "Bedrock", which includes Marketplace "… (Amazon Bedrock Edition)") → `billing_api`. CloudWatch `GetMetricData` `SEARCH('{AWS/Bedrock,ModelId} …', 'Sum', 3600)` for Input/Output/CacheRead/CacheWrite tokens + Invocations per model per hour → `provider_api` with API-equivalent cost. STS `GetCallerIdentity` for the account. Requests are SigV4-signed in stdlib. | `api_key` | Off by default because Cost Explorer costs **$0.01 per request**: run `tally providers enable bedrock`. Credentials: `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`[/`AWS_SESSION_TOKEN`], options `access_key_id` + `tally keys set bedrock` (secret), or a static profile in `~/.aws/credentials` (`AWS_PROFILE` / option `profile`). Region: `region`/`regions` option, `AWS_REGION`, the profile's region, else `us-east-1`. IAM: `ce:GetCostAndUsage`, `cloudwatch:GetMetricData`, `sts:GetCallerIdentity`. Throttles: `ce_interval_hours` (6), `cw_interval_minutes` (60). Toggles: `cost_explorer=false`, `cloudwatch=false`. | **implemented** (SSO / assume-role / `credential_process` profiles are not resolved because that needs the AWS CLI/SDK; export credentials instead). Untested live: no AWS credentials on this machine. |
| `vertexai` | Vertex AI | Cloud Monitoring `timeSeries.list`: `aiplatform.googleapis.com/publisher/online_serving/token_count` (by `model_user_id` + `type`) and `…/model_invocation_count`, hourly `ALIGN_SUM` → `provider_api` with API-equivalent cost. | `local_auth` | Off by default (ADC is common): `tally providers enable vertexai`. Credentials: `gcloud auth application-default login` (authorized_user ADC) or a service-account key via `GOOGLE_APPLICATION_CREDENTIALS` / option `credentials_file`. Project: option `project_id`, `GOOGLE_CLOUD_PROJECT`/`GCLOUD_PROJECT`/`CLOUDSDK_CORE_PROJECT`, SA `project_id`, the active gcloud config, then ADC `quota_project_id`. Needs `monitoring.timeSeries.list`. Option `interval_minutes` (60). | **implemented** (access tokens are minted in memory; ADC files are never written). Quota windows (CodexBar's quota-percent view) are not implemented. Claude-on-Vertex usage logged by Claude Code (`@` model ids) belongs to the `claude` provider. Untested live: no ADC on this machine. |

## Codex details

- **Token semantics.** OpenAI `input_tokens` includes `cached_input_tokens` and `cache_write_input_tokens`, and `output_tokens` includes `reasoning_output_tokens`. Tally emits `Input = input − cached − cacheWrite`, `CacheRead = cached` (max of `cached_input_tokens` and `cache_read_input_tokens`), `CacheWrite = cacheWrite`, `Output = output − reasoning`, `Reasoning = reasoning`. Pricing charges Reasoning at the output rate, so cost equals pricing the raw output once. Nothing is double counted.
- **Ledger rows** (`token_usage_record`, newer Codex): per-response usage with a `response_id`. These are authoritative, as in CodexBar. Only rows whose `thread_id` matches the file's leaf session are counted, because copied ancestor rows belong to the ancestor's file. `DedupeKey = codex:resp:<response_id>`. Once a file has a ledger row, its `token_count` events are treated as mirrors. A mirror written just before its ledger row is dropped.
- **Legacy `token_count`** events use the cumulative `total_token_usage` plus `last_token_usage`, handled the same way as CodexBar:
  - A repeated snapshot counts 0.
  - The first snapshot counts `last`. If that `last` is all zero, the snapshot is inherited (compact fork/resume) and counts 0.
  - Later snapshots count `total − previous` when it is ≤ `last` component-wise. Otherwise they count `last`.
  - Stale regressions (the tokscale 98% rule) are skipped. A genuine counter reset counts `last` and rebases.
  - Records before `subagent_history_start_ordinal` are inherited and count 0.
- **Fork/resume/subagent overcount** (CodexBar issue 2037): child rollouts copy their ancestors' `token_count` rows with rewritten timestamps but identical usage vectors. Each legacy event's `DedupeKey` is `codex:tc:<family root>␟<total vector>|<last vector>`. The family root comes from embedded ancestor `session_meta` rows (`forked_from_id` / `parent_session_id`, or the first embedded ancestor for subagents), and is resolved again across files in `Collect`. A copied row therefore collapses onto the ancestor's identical row, and only the child's own deltas count.
- **Model** comes from `turn_context.model` (authoritative). For ledger rows it is taken from the turn's `turn_id`, with `thread_settings_applied.thread_settings.model` as a fallback. **Project** is the basename of the latest `cwd` from turn_context / thread_settings / session_meta. **Account key** is `creator_account_id` from session_meta, falling back to the `auth.json` account.
- **Account.** `auth.json` → id_token claims: `email` (label), `chatgpt_account_id` (key), and `chatgpt_plan_type`, mapped as follows. `auth_mode: apikey` maps to billing mode `api`.

  | Plan type | Plan | Price |
  |---|---|---|
  | plus | Plus | $20 |
  | pro | Pro | $200 |
  | free | Free | $0, billing mode `free` |
  | team / business / enterprise / go / edu | (plan name) | unknown (nil) |
- **Limits.** `primary_window` / `secondary_window` are classified by window length the same way as CodexBar's normalizer: 300 min → `session` ("5-hour session"), 10080 min → `weekly`, otherwise `primary`/`secondary`. `additional_rate_limits` (for example Spark) become `<slug>_session` / `<slug>_weekly`. Credits (`has_credits && !unlimited`) become a `credits` limit with `Limit = remaining balance` and `Used = nil`. Log-derived `resets_in_seconds` is converted to an absolute time relative to the event timestamp. A window whose reset time has passed reports 0% with no reset time.
- **Not handled:**
  - `archived_sessions/*.jsonl.zst` (zstd-compressed archives) is skipped because stdlib has no zstd.
  - The priority/"fast" service-tier multipliers are not applied: pricing has no tier support.
  - Pi/OMP/OpenCodex/OpenCode histories are not imported.

## Validation on this Mac (read-only, aggregates only)

`TALLY_REAL_CODEX=1 go test -run TestRealCodex -v ./internal/providers/codex/`

The run covered 15 rollouts (409 MB) plus 2 `.zst` archives, which were skipped:

- **Volume and speed:** 800 ledger events, parsed in about 0.75 s on a cold cache.
- **Tokens:** raw input 128,387,218 (cached 125,141,248), raw output 423,961 (reasoning 199,875). This exactly matches an independent Python sum of the ledger rows.
- **Legacy path:** with ledger rows stripped, the `token_count` path gives 127,609,773 / 415,675. This matches an independent delta computation. It is about 0.6% lower than the ledger because a few responses have no `token_count` mirror.
- **Cost and plan:** API-equivalent cost $23.25 for `gpt-6.1-sol`. Plan detected as Plus, subscription.
- **Limits:** live `wham/usage` returned a weekly window. The log fallback also works: `TALLY_REAL_CODEX_NOAPI=1`.

## Build / test

```
cd agent
go build ./internal/providers/codex/... ./internal/providers/openai/... ./internal/providers/azureopenai/... ./internal/providers/bedrock/... ./internal/providers/vertexai/... ./internal/providers/all/...
go test  ./internal/providers/codex/... ./internal/providers/openai/... ./internal/providers/azureopenai/... ./internal/providers/bedrock/... ./internal/providers/vertexai/...
```
