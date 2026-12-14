# tally agent

Go CLI + background daemon that reads local AI-tool logs / vendor usage APIs, buckets usage
into UTC hours and uploads **numbers only** to the Tally server (see `/SPEC.md`).

The server an agent talks to is `$TALLY_SERVER`, then `server` in its config (set by the
installer with `tally server URL`, or by `tally login --server URL`), then the fallback
compiled into the binary (`http://localhost:3000`). Release builds never change that
fallback, so the same commit builds the same bytes for every install and one signed
release covers all of them. The background service is a launchd LaunchAgent on macOS and
a systemd user unit on Linux.

```
make build            # bin/tally
make install          # build + copy to ~/.local/bin/tally
make test-core        # runtime, cli, pricing, upload, config, cache, state, service tests
make pricing          # refresh internal/pricing/pricing.json from LiteLLM (+ web/public/pricing.json)
make release          # cross-compile reproducibly, version from ./VERSION
                      # → ../web/public/downloads/tally_<os>_<arch>.tar.gz + checksums.txt + version.txt
```

## Commands

```
tally login [--server URL] [--no-browser]   device-code login, saves token (config 0600)
tally server [URL]                          show, or set before login, the server this machine uses
tally logout
tally status
tally sync [--dry-run] [--provider id[,id]] [--json] [--full] [--verbose]
tally daemon [--verbose] [--once]
tally service install|uninstall|status      launchd (macOS) / systemd --user or system (Linux) / @reboot cron fallback
                                            (the installer runs `service install`; the daemon idles until login)
tally providers [--detected] [--json]
tally providers enable|disable <id>
tally keys set <id>   (stdin or hidden prompt via stty -echo)
tally keys rm <id> | tally keys ls
tally version
tally update [--check] [--force]             also runs daily inside the daemon (TALLY_AUTO_UPDATE=0 to disable)
# every sync also refreshes model prices from the public price list (TALLY_LIVE_PRICING=0 to disable)
```

## Versioning

`VERSION` holds the agent's semver (`MAJOR.MINOR.PATCH`); releases embed it and publish it as
`/downloads/version.txt`, which installed agents compare against once a day to update
themselves. The repo's pre-commit hook (`git config core.hooksPath .githooks`) bumps PATCH
automatically on any commit that changes shipped agent code; bump MINOR/MAJOR yourself with
`scripts/bump-version.sh minor|major` for feature or breaking releases.

## Layout

| path | what |
|---|---|
| `cmd/tally` | entrypoint; `main.version` / `main.defaultServer` set by `-ldflags -X` |
| `internal/core` | provider contract (read-only) |
| `internal/providers/<id>` | provider plugins, blank-imported by `internal/providers/all` |
| `internal/pricing` | embedded `pricing.json` with price history, `CostAt()`, `Build()` + `overrides.json`, live refresh (`Live`), model-name normalisation |
| `internal/runtime` | provider orchestration, dedupe, hour bucketing, ledger merge, upload |
| `internal/upload` | HTTP client: device login, ingest (chunked + retried), agent config |
| `internal/cache` | `core.FileCache` impl (gob, keyed by provider+path+size+mtime) |
| `internal/config` | `~/.config/tally/config.json`, env overrides |
| `internal/state` | `~/.local/state/tally`: `buckets.json`, `providers.json`, `last_sync.json`, `filecache.gob`, `pricing-live.json`, `agent.log`, lock |
| `internal/service` | launchd plist / systemd unit |
| `internal/cli` | commands |
| `scripts/` | `update-pricing.sh`, `genpricing/`, `build-release.sh` |

## Runtime semantics (for provider authors)

- Every run, each enabled + detected provider gets `Collect` with a 60s budget (8 in parallel,
  panics recovered). `env.Since` = 90 days back on the first successful run, then
  last success − 48h.
- Return **all** events you know about since `env.Since` every run (use `env.Cache.Events` so
  unchanged files cost nothing). Do not return only "new since last run" increments: the runtime
  recomputes absolute hour totals.
- Events with the same `DedupeKey` (per provider) are collapsed; the copy with the most tokens wins.
- `Result.Replace=false`: each bucket field is merged as `max(previous, new)` so partial runs
  (timeouts, rotated logs, truncated API windows) never shrink a reported bucket.
  `Result.Replace=true`: the event totals overwrite their buckets (authoritative vendor numbers).
- If `CostUSD` is 0 and the source isn't `billing_api`, the runtime fills it with `pricing.CostAt`
  at the event's time.
- `Project` is reduced to a basename; empty `Model` becomes `unknown`.
- Only buckets whose hash changed since the last accepted upload are sent (ledger kept 120 days).
  Limits and accounts are sent on every sync. ≤5000 usage rows / ≤500 limits per request.
- `env.Options["tally.explicitly_enabled"] == "true"` when the user ran `tally providers enable <id>`
  (consent for Keychain reads in the daemon, per SPEC).

## Pricing

`internal/pricing/pricing.json` is generated from LiteLLM's model price table plus CodexBar
fallbacks by `scripts/update-pricing.sh` (or `make pricing`); it also copies the file to
`web/public/pricing.json` for `GET /api/pricing`. Current version `2026.12.12-da11d381`,
3,806 models. The generator is a thin wrapper around `pricing.Build`; the hand-curated
fallbacks and aliases it layers on top live in `internal/pricing/overrides.json`.

The embedded table is only the starting point. `pricing.Live` (run at the start of every
sync) fetches the same LiteLLM list, at most once an hour and with `If-None-Match`, builds
the table with `pricing.Build` and, when a price changed or a model was added, saves it
as `pricing-live.json` in the state dir and makes it the active table. Each change is
dated at that refresh (`pricing.Supersede`), so it applies to usage from then on and
never to hours already priced. A model the list stops carrying keeps its last price; a
failed fetch, or a list that lost a fifth of its models, changes nothing. A refresh always
builds on the saved file, so the daemon and a manual `tally sync` share one history.
`TALLY_LIVE_PRICING=0` or `"live_pricing": false` stops the refresh (the saved table stays
in use); `TALLY_PRICING_URL` points it at another copy of the list. A release with a
regenerated table is therefore only needed to give new installs a current starting point.

`pricing.CostAt(provider, model, at, tokens)` prices tokens at the rate in effect at `at`, the
time the usage happened. The table keeps every superseded price in `history` (maintained by
the generator on each refresh), so a price change only affects later usage and re-reading old
logs reproduces their original cost; see the package doc. Token fields: `Input` = uncached
prompt tokens, `CacheRead`, `CacheWrite`, `Output`, and `Reasoning` (priced at the output rate; only for reasoning
tokens NOT already in `Output` — Codex/OpenAI include them in output, so leave Reasoning 0
or subtract). Missing cache rates fall back to the input rate; long-context tiers are not
applied; unknown models cost 0. Lookup normalises route prefixes (`openai/`, `openrouter/x/`,
Bedrock `us.anthropic.…-v1:0`, Vertex `@date`), dates, Claude spellings (`claude-4.5-sonnet` →
`claude-sonnet-4-5`), then falls back to the longest known prefix (`gpt-5-codex-high` →
`gpt-5-codex`).

Pricing lookup only affects cost. Uploaded model names are grouped on the server by
`web/src/lib/model-name.mjs`, which strips router prefixes, deployment/role/reasoning/context
tags and local quantisation/build tags so one model is one row.
