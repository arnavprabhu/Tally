# Changelog

All notable changes to Tally are documented here.

The GitHub release workflow (`.github/workflows/release.yml`) extracts the matching
`## vX.Y.Z` section from this file as the release notes for each tag. When cutting a
release, add concise user-facing bullets under `## Unreleased` (or directly under
`## vX.Y.Z — YYYY-MM-DD`) and stage `CHANGELOG.md`; `.githooks/pre-commit` will
validate the notes and automatically promote `## Unreleased` to the bumped version.

## Unreleased

## v0.3.21 — 2027-01-02

### Pricing
- Refreshed the embedded and `/api/pricing` model price table to `2027.01.02-bf39a93d` (4,000 models; +85 models including `grok-5-beta`, `evon-v3.5`, `nemotron-3p5-super-vl`, `ultramarine-1p5-flash`, `oathbreaker-hy4.1-flash`, `oathbreaker-muse-glimmer-1.5`, `kimi-k3p2-flash` Fireworks routes, `kimi-k3.1-pro-spot`, `glm-5p4-spot`, `muse-spark-open-ultrafast`, and Databricks `system.ai.*` models; 48 price updates archived in history).

### Releases & Operations
- GitHub releases now publish structured release notes extracted from `CHANGELOG.md` (with automatic `## Unreleased` promotion and pre-commit validation).
- `web/scripts/restore-dump.mjs` now advances `limit_history_id_seq` after restoring rows so subsequent ingests cannot hit duplicate primary-key errors.
- `/api/ingest` database error logs now include the underlying Postgres error cause for faster diagnosis.

## v0.3.20 — 2026-12-27

- Refreshed the pricing table to `2026.12.28-f048f195` (3,915 models; added `claude-opus-5-6`, `claude-sonnet-5-6`, `gpt-6.2-cyber`, `gpt-6.3-astra-law`, `kimi-k3.2-flash`, `muse-glimmer-1-5-30b`, and aliases for `gemini-4-helium` and `muse-glimmer-1.5-30b`).

## v0.3.19 — 2026-12-18

- Refreshed the pricing table to `2026.12.18-402f6f7b` (3,856 models; added `mistral-5-flash`, `mistral-5-nano`, `gemini-helium`, `minimax-m4` on Fireworks, and `deepseek-v4p1-flash-1214-flex`).

## v0.3.18 — 2026-12-16

- Refreshed the pricing table to `2026.12.16-f0845a2a` (3,836 models; added `gpt-6.3-astra` on Azure, `deepseek-v4.1-flash-1214`, `glm-5-4`, and `minimax-m4-highspeed`).

## v0.3.17 — 2026-12-13

- Added self-hosted update tooling (`scripts/update.sh`), automatic version tagging (`.githooks/post-commit`), and a GitHub release workflow (`.github/workflows/release.yml`) that reproducibly rebuilds and verifies each tag against its signed manifest.
- One signed agent build for every install: removed compiled-in server URLs in favor of `tally server`.
