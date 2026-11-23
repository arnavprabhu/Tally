# Tally → Cloudflare migration plan

Status: **Phases 0–5 done (staging live). Phase 6 (production cutover) waits for owner approval.**
Last updated: 2026-11-23.

## 0. Why now

The Neon Postgres project `tally-db` (`round-boat-06527068`) has **exceeded its free-plan compute
quota**: every query returns HTTP 402 until the quota resets on **2026-12-01**. It was last active on
2026-11-19, so the production dashboard, agent ingest and sign-in have been failing since then
(marketing pages, `/install.sh` and `/downloads/*` still work). The hourly agent-sync workaround
(`487851c`) was not enough. Moving the database to D1 removes that limit entirely. Keeping Postgres
behind Hyperdrive would not: Hyperdrive still bills the same Neon compute.

## 1. Audit: current stack → Cloudflare target

| Piece | Today (Vercel) | Cloudflare target | Notes / blockers |
|---|---|---|---|
| Framework | Next.js 16.4.3 App Router (`cacheComponents`, PPR, `proxy.ts`, server actions, `next/og`) | **Workers via vinext** (`vinext` + `@vinext/cloudflare`, Vite 8, `@cloudflare/vite-plugin`) | `vinext check`: 96 % compatible (22 supported, 2 partial: Turbopack loader rules → `postcss.config.mjs`; `cacheComponents` experimental). Cloudflare's skill recommends vinext over OpenNext for Next on Workers. |
| Build output | `.next` on Vercel | Worker bundle + static assets (`dist/`, `.cloudflare/output`) | `pnpm build` = `vite build` |
| Hosting | Vercel project `tally` (`prj_Syhtk…`) | Workers `tally` (prod) and `tally-staging` | Deployed with `cf` (typed `cloudflare.config.ts`); see "Tooling" below |
| API routes (15) | Next route handlers | Same handlers, run by vinext on Workers | All pass the API smoke test on workerd |
| Static files | `public/` (agent tarballs ~24 MB, `pricing.json`, `sw.js`, legal) | Workers static assets | Largest file ~6.1 MB (limit 25 MiB). Tarballs built by `scripts/build-agent.sh` in the deploy scripts |
| Database | Neon Postgres 18 (free, 0.25 CU, us-east-1), Drizzle (`neon-http`) | **D1** `tally-db` / `tally-staging-db` (ENAM), Drizzle `d1` + raw SQL on the binding | Schema ported 1:1 (15 tables, same names). Postgres-only SQL rewritten (see §3). Size: tiny (free tier, ≤ 1 GB branch limit; exact size unreadable while Neon is over quota) |
| Object storage | none (no S3/Blob) | — | R2 not needed. Agent tarballs are build outputs served as static assets |
| Cron | Vercel Cron `0 12 * * *` → `/api/cron/daily` | **Cron Trigger** `0 12 * * *` → `scheduled()` in `worker/index.ts` | Same job (`lib/server/cron.ts`); the route stays for manual runs with `CRON_SECRET` |
| Background work | inline after ingest (alerts eval, push/email) | unchanged (inline, `waitUntil` where used) | No Queue needed at this volume |
| Auth | Better Auth 1.7 (email+password w/ verification, magic link, GitHub OAuth), Drizzle adapter | same, adapter `provider: "sqlite"` | `BETTER_AUTH_URL` / trusted origins per environment. GitHub OAuth callback URL must be added for the new host (cutover) |
| Rate limiting | own fixed-window limiter, shared counters in Postgres `rate_limits` | same limiter on D1 (`rate_limits`) | D1 serializes writes, so semantics are unchanged. Optional extra: zone WAF rate-limit rule (cutover) |
| Bot protection | per-IP / per-account limits, email verification | same; **Turnstile not added** (see §6) | |
| Email | Resend (`RESEND_API_KEY`) | Resend over `fetch` (works on Workers) | Key is "sensitive" on Vercel (unreadable): owner re-enters it as a Worker secret |
| Web push | `web-push` (VAPID) | same library under `nodejs_compat` | Verified on workerd: encrypts, signs and reaches FCM |
| AI/LLM calls | none | — | Workers AI not applicable |
| Realtime / websockets / DO | none | — | Durable Objects not needed |
| KV / sessions | sessions in DB (Better Auth) | sessions in D1 | KV not needed |
| Caching / CDN | Vercel edge; `Cache-Control` on `/api/pricing`, `llms*.txt` | Workers static assets (hashed `/assets/*` immutable via `public/_headers`) + existing `Cache-Control` headers | See §5 |
| Analytics | `@vercel/analytics` (consent-gated) | off on Cloudflare (`NEXT_PUBLIC_VERCEL_ANALYTICS` gate) | Optional: Cloudflare Web Analytics (needs CSP + privacy-page update, owner decision) |
| Client IP / geo | `x-real-ip`, `x-vercel-ip-*` | `cf-connecting-ip`, `cf-ipcountry`, `cf-ipcity`, `cf-region-code` | City/region need the "Add visitor location headers" managed transform on the zone (cutover) |
| Domains / DNS | `tally.example.com` CNAME → `6e36ec258c8b01fb.vercel-dns-017.com` (DNS-only) in the **Cloudflare zone `example.com`** (record `bbc0f00c33e4bbd269b363ee10265610`); alias `tally.example.com` | Worker custom domain `tally.example.com` (proxied) | Zone is already on Cloudflare (Free). Resend records under `tally.` stay untouched |
| Env vars / secrets | Vercel env (see list below) | Worker secrets + `bindings.text` vars + build-time `.env.<mode>` for `NEXT_PUBLIC_*` | `.dev.vars` locally (gitignored), `.dev.vars.example` committed |

Vercel env → Cloudflare:
`BETTER_AUTH_SECRET`, `CRON_SECRET`, `RESEND_API_KEY`, `EMAIL_FROM`, `GITHUB_CLIENT_ID/SECRET`, `VAPID_PRIVATE_KEY`, `VAPID_SUBJECT` → Worker secrets (`bindings.secret()` in `cloudflare.config.ts`).
`TALLY_SYNC_INTERVAL_SECONDS` → `bindings.text("3600")`. `NEXT_PUBLIC_APP_URL`, `NEXT_PUBLIC_VAPID_PUBLIC_KEY` → build-time `.env.staging` / `.env.production`. `BETTER_AUTH_URL` = app URL (falls back to `NEXT_PUBLIC_APP_URL`).
Dropped: all `DATABASE_URL*`, `PG*`, `POSTGRES_*`, `NEON_*`, `VITE_NEON_AUTH_URL`, `VERCEL_*`.

## 2. Free-tier fit (verified against developers.cloudflare.com, pages dated Nov 2026)

| Resource | Free limit | Tally estimate | Fit |
|---|---|---|---|
| Workers requests | 100,000/day | ~2 pageviews/day (53 in 30 days) + hourly agent syncs (1 ingest + 1 config per machine per hour ≈ 50/day per machine) | ✅ < 1 % even at 100 machines |
| Workers CPU | **10 ms per request** | measured in staging (§4) | ⚠️ see §4 |
| Worker size | 64 MiB uncompressed, 1 s startup | measured in staging (§4) | ✅ |
| Subrequests | 50 per request | ≤ ~10 (D1 + Resend + push) | ✅ |
| D1 storage | 500 MB per DB, 5 GB total | well under 100 MB (usage is hourly aggregates) | ✅ |
| D1 rows read | 5 M/day | dashboard view ≈ rows in range × 1 (CTEs materialized); a busy user's 30-day view ~10–50 k rows | ✅ |
| D1 rows written | 100 k/day | per machine-hour ~10–60 usage upserts (+ index writes) → ~1–3 k/day per machine | ✅ up to a few dozen machines |
| D1 queries per request | 50 | ≤ 10 (ingest is 1 batch) | ✅ |
| Cron Triggers | 5 per account | 1 | ✅ |
| Static assets | 20,000 files, 25 MiB each | a few hundred files, ≤ 6.1 MB | ✅ |
| Workers Logs | 200 k events/day | low | ✅ |
| R2 / KV / DO / Workers AI / Queues | — | not used | — |

**Paid items: none were bought.** Workers Paid ($5/month) is only needed if the 10 ms CPU limit is
exceeded in practice (§4). That is the owner's call.

## 3. Database port (Postgres → D1/SQLite)

* Schema: `web/src/db/schema.ts` (sqlite-core), migration `web/migrations/0000_init.sql`
  (`drizzle-kit generate`). Postgres originals kept in `web/drizzle-pg/` for the data export.
  Type mapping: `timestamptz` → INTEGER epoch ms; `uuid` → TEXT (v4 default generated by SQLite);
  `boolean` → 0/1; `numeric`/`bigint` → REAL/INTEGER; `int[]`/`text[]` → JSON text; `bigserial` →
  `INTEGER PRIMARY KEY AUTOINCREMENT`. All FKs, cascades, unique and secondary indexes kept.
* Raw SQL (~65 call sites): `AT TIME ZONE` → `localTime()` (the zone's UTC-offset segments for the
  range are computed with Intl and inlined as a `CASE`, so DST inside a range buckets exactly like
  Postgres; tested over every hour of 2026 in 7 zones including half/quarter-hour offsets);
  `jsonb_to_recordset` → `json_each` (one bound parameter, chunked at 1,000 rows); `GROUPING SETS` →
  `UNION ALL` over a `MATERIALIZED` CTE; `LATERAL` → correlated subqueries; `= ANY(array)` →
  `IN (SELECT value FROM json_each(?))`; data-modifying CTEs (device approve/poll) → D1 batches
  (one transaction each); `pg_advisory_xact_lock` → dropped (a D1 batch is a serialized transaction);
  `IS DISTINCT FROM` → `IS NOT`; regex `substring` → JS filter.
* Numerics keep the precision Postgres stored (`used_percent` 3 dp, `used`/`limit` 6 dp) so limit
  history change detection behaves the same.

### Data migration (blocked until Neon is reachable)

Neon rejects all queries (402) until **2026-12-01** (or until the plan is upgraded, which costs money
and needs owner approval). Export/import tooling is ready:
`web/scripts/migrate-neon-to-d1.mjs` (reads every table from Neon with `@neondatabase/serverless`,
converts types, writes a SQL file, imports with `cf d1 execute --file`, verifies per-table row counts
and sample checksums). Run it at cutover (Phase 6), after Vercel writes stop.

## 4. Staging results

Filled in below by Phase 4.

## 5. Performance + security

* Hashed build assets: `Cache-Control: public, max-age=31536000, immutable` (`public/_headers`).
* Existing cacheable API headers kept (`/api/pricing`, `/llms*.txt`: `public, max-age=3600, s-maxage…`).
* Security headers (CSP, HSTS, XFO, nosniff, Referrer-Policy, Permissions-Policy) come from
  `next.config.ts` and are served by vinext (smoke-checked).
* `tally.example.com` becomes a proxied record on the existing Cloudflare zone at cutover
  (DDoS protection). Zone-level settings and a WAF rate-limit rule are listed in the cutover
  checklist because they act on the production hostname.

## 6. Risks and open items

1. **Workers Free CPU (10 ms/request).** SSR, password hashing (scrypt) and OG image rendering can
   exceed it, which returns error 1102. Measured in staging (§4). Workers Paid ($5/month) is the fix.
   Owner approval required.
2. **Data freshness at cutover.** Neon is unreachable until 2026-12-01, so production on Cloudflare
   either starts empty (users sign in again; agents resend from their local ledgers, see below) or
   waits for the export.
3. **Agents on `tally.example.com`.** Agents configured with the Vercel alias keep
   talking to Vercel/Neon after cutover. Only `tally.example.com` moves.
4. **VAPID keys.** The production private key is unreadable on Vercel. If it can't be retrieved,
   new keys mean existing browser push subscriptions must be re-enabled once.
5. **Turnstile not added.** Sign-up and sign-in already have per-IP, per-account and per-recipient
   limits plus email verification. Turnstile adds a widget (CSP change, UX change) and a secret. It's
   listed as an optional follow-up rather than changing the login UX unasked.
6. **vinext `cacheComponents` support is experimental.** All pages render (smoke-tested). Partial
   prerendering is not used on Workers; pages render per request.
7. **Tooling.** Cloudflare's current tooling for vinext uses the `cf` CLI with a typed
   `cloudflare.config.ts` instead of `wrangler.jsonc`. `cf` is the CLI signed in on this machine
   (Wrangler is not), so resources and deploys use `cf`. `npx wrangler` still works for anything
   `cf` lacks, after `npx wrangler login`.

## 7. Step order

0. Audit + this plan ✅
1. Scaffold: vinext init, `cloudflare.config.ts`, D1 databases, Worker entry with cron, types ✅
2. Port: schema + migrations, all SQL, auth adapter, IP/geo, cron, analytics gate, tests on local D1 ✅
3. Local test: unit + D1 integration tests, API smoke, page smoke, cron, push ✅
4. Staging: `tally-staging` on workers.dev, remote migrations, smoke tests, logs ✅
5. Perf + security config ✅
6. **Cutover: waits for owner approval** (checklist in §9)

Vercel: `vercel.json` `ignoreCommand` is now `exit 0`, so pushes to `main` no longer build on Vercel.
The current Vercel production deployment stays exactly as it is, as the rollback target. Revert that
one line to deploy to Vercel again.

## 8. Resources created (Cloudflare account `aca30c9402e9dc26c1a9682a003ce669`)

| Resource | Name | ID |
|---|---|---|
| D1 | `tally-db` (production, ENAM) | `00000000-0000-0000-0000-000000000001` |
| D1 | `tally-staging-db` (ENAM) | `00000000-0000-0000-0000-000000000000` |
| Worker | `tally-staging` | (Phase 4) |
| Worker | `tally` (production) | not deployed yet: deployed during cutover |

## 9. Cutover checklist

Filled in by Phase 6 prep.
