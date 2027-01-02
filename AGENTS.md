# Tally — Agent Guide

Instructions for coding agents working in this repository.

## Repository layout

- `agent/` — Go CLI + background daemon (`cmd/tally`, `internal/`, `VERSION`, `release/release.txt{,.sig}`).
- `web/` — Next.js dashboard + ingest API + Drizzle Postgres schema (`web/AGENTS.md` has Next.js notes).
- `scripts/` — Release, signing, update, and release-notes helpers.
- `CHANGELOG.md` — Source of truth for user-facing release notes published on GitHub Releases.
- `.deploy/DEPLOYMENT.md` — Private (gitignored) runbook for the maintainer's own machines and deploy commands. Read it whenever asked to deploy or check live hosts.

## Releases and GitHub release notes (required)

Every agent release is cut from `main` with `.githooks` active (`git config core.hooksPath .githooks`) and published by `.github/workflows/release.yml` when the `vX.Y.Z` tag is pushed.

**Always write release notes in `CHANGELOG.md` before committing a release:**

1. Add concise, user-facing bullet points under `## Unreleased` in `CHANGELOG.md` (or directly under `## vX.Y.Z — YYYY-MM-DD` if you manually bumped `agent/VERSION` with `scripts/bump-version.sh minor|major`).
2. Stage `CHANGELOG.md` alongside your code/pricing changes.
3. Run `git commit`:
   - `.githooks/pre-commit` verifies that `CHANGELOG.md` has release notes for the release (aborting before bumping/signing if missing), promotes `## Unreleased` to `## vX.Y.Z — YYYY-MM-DD` (leaving a fresh `## Unreleased` heading above it), bumps `agent/VERSION`, and signs `agent/release/release.txt{,.sig}`.
   - `.githooks/post-commit` tags the signed release commit as `vX.Y.Z`.
4. Push with `git push --follow-tags origin main`.
   - `.github/workflows/release.yml` rebuilds and verifies the binaries against `agent/release/release.txt{,.sig}`, renders the release body via `scripts/release-notes.sh github`, and creates the GitHub release with those notes visible.
5. Verify the GitHub release workflow succeeds (`gh run list` / `gh release view vX.Y.Z`).

For non-release commits that touch agent code without cutting a release, use `TALLY_NO_RELEASE=1 git commit …`.

## Common checks

- Agent: `cd agent && go test ./... && go vet ./...`
- Pricing refresh: `cd agent && make pricing` (also updates `web/public/pricing.json`; update the version/count in `SPEC.md` and `agent/README.md` to match).
- Web: `cd web && pnpm typecheck && node --test src/lib/free-model.test.mjs src/lib/model-name.test.mjs src/lib/release-keys.test.mjs src/lib/server/data-helpers.test.mjs`
- Local agent release tarballs: `sh web/scripts/build-agent.sh`
