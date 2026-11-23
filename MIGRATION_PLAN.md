# Tally → Cloudflare migration plan

Status: **Phases 0–5 done (staging live). Phase 6 (production cutover) waits for owner approval, and production needs Workers Paid ($5/month).**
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
| Caching / CDN | Vercel edge; `Cache-Control` on `/api/pricing`, `llms*.txt` | Workers static assets (hashed `/_next/static/*` immutable via the `_headers` file vinext generates) + existing `Cache-Control` headers | See §5 |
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
| Workers CPU | **10 ms per request** | median 7–122 ms by route; sign-up about 100 ms (§4) | ❌ needs Workers Paid |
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

**Paid items: none were bought.** Staging shows the 10 ms CPU limit is exceeded in practice (§4),
so **Workers Paid ($5/month) is required for production**. The owner decides.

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
`web/scripts/migrate-neon-to-d1.mts` (reads every table from Neon with `@neondatabase/serverless`,
converts types in Postgres, writes a JSON dump, imports with `cf d1 raw` batches of `INSERT OR IGNORE`, verifies per-table row counts
and full-content checksums). `selftest` exercises it against local D1. Run it at cutover (§9).

## 4. Staging results

Staging: **https://tally-staging.example.workers.dev** (Worker `tally-staging`, D1 `tally-staging-db`).
Deployed with `pnpm deploy:staging --secrets-file <file>` (`scripts/cf-deploy.mjs`). Staging has
its own throwaway `BETTER_AUTH_SECRET`/`CRON_SECRET`/VAPID pair and no Resend key. Staging emails
go to the Worker log (`TALLY_ENV=staging` only), which is how the smoke tests verify sign-ups.

| Check | Local (workerd + local D1) | Staging |
|---|---|---|
| `pnpm test:server` (unit + D1 integration + DST bucketing) | ✅ 6/6 | n/a |
| Other unit tests (`release-keys`, `safe-next`, `data-helpers`) | ✅ 11/11 | n/a |
| `tsc --noEmit` | ✅ | n/a |
| API smoke (`smoke-api.mjs`: sign-up + email verification, device flow, agent config, ingest ×2, CSV, installer, pricing) | ✅ | ✅ |
| Page smoke (`smoke-pages.mjs`: every sitemap page, OG images, metadata, static files, 404, security headers, all dashboard pages signed in) | ✅ 173 checks (production-mode build) | see below |
| Cron (`scheduled()` + `/api/cron/daily` with/without bearer) | ✅ | trigger registered (`0 12 * * *`) |
| Web push (`web-push` under workerd → FCM) | ✅ reaches FCM | n/a (needs a real browser) |
| Remote D1 migration + data import path (`cf d1 raw`) | ✅ selftest | ✅ 3,000-row synthetic import, values exact, then removed |
| Installer / `llms.txt` / device URLs point at the staging host | — | ✅ (`cf-deploy.mjs` checks the live installer) |

**CPU time (Workers Free limit: 10 ms/request)**, from Workers Observability on staging:

| Route | median CPU | max CPU |
|---|---|---|
| `/` (incl. cold starts) | 122 ms | 219 ms |
| `POST /api/auth/sign-up/email` (scrypt) | 97 ms | 178 ms |
| `/docs`, `/providers` | 39–44 ms | 44 ms |
| `/api/health` | 24 ms | 36 ms |
| `/providers/:id` | 19 ms | 48 ms |
| `/install.sh`, `/llms.txt` | 20–26 ms | 26 ms |
| `/api/ingest` | 7 ms | 16 ms |
| `/api/device/poll`, `/api/pricing` | 7–8 ms | 8 ms |

81 of 116 sampled requests used more than 10 ms. Cloudflare tolerates some overruns, then starts
failing requests with **error 1102 (Worker exceeded resource limits)** or rejecting them up front with a 503:

| Smoke run against staging | Result |
|---|---|
| API smoke (about 20 requests) | ✅ all pass |
| Page smoke, unpaced (about 170 requests in seconds) | ❌ 1102s after about 150 requests (40 `exceededCpu` logged) |
| Page smoke, 1 request/s | ❌ sign-up 1102 after about 150 checks |
| Page smoke, **1 request every 3 s** | ❌ **46 of 161 checks** 503 (provider pages, about 19 ms CPU each); everything recovers to 200 within minutes |

Every route works when it isn't throttled: each failed page returns 200 when fetched again. OG
images, sign-up, verification, the device flow, ingest and CSV export were all exercised on staging.
**Verdict: Workers Free can't serve this app reliably. A slow sustained crawl (a search bot walking
the 100+ provider pages) already trips the CPU limit, and every password sign-in costs about 100 ms
CPU. Workers Paid ($5/month) is required for production.** Needs owner approval; nothing was purchased.

Worker bundle about 2.6 MB of code (plus about 26 MB of static assets, mostly agent tarballs). Startup
is well within limits.

## 5. Performance + security

Verified on staging:
* Hashed build assets (`/_next/static/*`): `Cache-Control: public, max-age=31536000, immutable`
  (vinext-generated `_headers`). Agent downloads keep stable names across releases, so they stay
  on ETag revalidation (`max-age=0, must-revalidate`).
* Cacheable API responses keep their headers (`/api/pricing`: `public, max-age=3600, s-maxage=3600,
  stale-while-revalidate=86400`; `llms*.txt` likewise). Pricing is also cached per isolate. A
  Worker runs in front of the CDN cache, so these headers serve browsers and agents. Edge caching of
  Worker responses would need vinext's Workers Cache adapter, which isn't worth it at this traffic.
* Security headers on every page: CSP (`frame-ancestors 'none'`), HSTS (2 years), XFO DENY, nosniff,
  Referrer-Policy, Permissions-Policy. `/api/*`, `/install.sh` and `/downloads/*` are `noindex`.
* Staging is never indexed: `X-Robots-Tag: noindex, nofollow` on workers.dev builds plus a
  disallow-all `robots.txt` when `TALLY_ENV=staging`.
* Rate limiting: the app's own shared limiter (now on D1) covers sign-in (per IP and per
  account), auth emails (per recipient), device login, ingest auth failures, push subscribe and
  more. At cutover, add one zone WAF rate-limit rule (Free includes 1): `/api/auth/*` → 30 req/10 s
  per IP → block 10 s. This is a backstop in front of the Worker, which also saves CPU.
* DDoS: `tally.example.com` becomes a **proxied** Worker custom domain at cutover. It's DNS-only
  today (traffic goes straight to Vercel).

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
8. **Privacy page.** `/privacy` names Vercel (hosting, analytics) and Neon as processors. After
   cutover that should say Cloudflare. It's legal text, so the owner edits it.
9. **Production Worker not pre-deployed.** On its workers.dev URL it would accept sign-ups into the
   empty production D1 before the import. Someone could pre-register a real user's email, and
   `INSERT OR IGNORE` would then skip that user's real account. Production is deployed during cutover,
   right before the import, with `workers.dev` disabled.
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

| Resource | Name | ID / URL |
|---|---|---|
| workers.dev subdomain | `arnavprabhu` (account had none; required for any workers.dev URL) | `*.example.workers.dev` |
| D1 | `tally-db` (production, ENAM, empty, migrated at cutover) | `00000000-0000-0000-0000-000000000001` |
| D1 | `tally-staging-db` (ENAM, migration applied, smoke-test users only) | `00000000-0000-0000-0000-000000000000` |
| Worker | `tally-staging` (+ Cron Trigger `0 12 * * *`) | https://tally-staging.example.workers.dev |
| Worker | `tally` (production) | not deployed: first cutover step |

Nothing paid was bought. Nothing was deleted on Vercel, Neon or in DNS.

**Cost estimate: $5/month (Workers Paid, required, §4).** Workers Free would be $0 but fails under
light sustained load. Usage is far inside Paid's included 10 M requests and 30 M CPU-ms per month
(even 5,000 requests/day × 50 ms ≈ 7.5 M CPU-ms). D1 stays inside the included amounts either way.
Neon and Vercel can stay on their free plans as rollback, then be retired later by the owner.

## 9. Cutover checklist (Phase 6: run only after the owner's explicit OK)

**Decisions for the owner**
- [ ] Workers Paid ($5/month): required for reliable production (§4). Dashboard → Workers & Pages → Plans.
- [ ] Data: wait for Neon's quota reset (2026-12-01), or upgrade Neon now (paid) to export sooner,
      or start empty (users sign up again; agents re-send what their local ledgers still hold).
- [ ] Secrets for production (values only you have): `RESEND_API_KEY`, `EMAIL_FROM`,
      `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `VAPID_PRIVATE_KEY` + its public key, `VAPID_SUBJECT`.
      `BETTER_AUTH_SECRET`: reuse Vercel's if you have it (sessions survive), else a new one (everyone
      signs in once). `CRON_SECRET`: new.

**Steps** (from `web/`)
1. Fill `.env.production`: `NEXT_PUBLIC_VAPID_PUBLIC_KEY` (pair of the private key above).
2. Write the secrets to a JSON file outside the repo (`{"BETTER_AUTH_SECRET": "…", …}`, mode 600).
3. In `cloudflare.config.ts`, for production add `workersDev: false` and
   `domains: ["tally.example.com"]` (do this in step 7, not now).
4. `pnpm db:migrate:production`, then deploy without the domain first to load the code:
   `pnpm deploy:production --secrets-file <file>` (with `workersDev: false` there is no public URL yet).
5. Data: `pnpm dlx tsx scripts/migrate-neon-to-d1.mts export --out dump.json` (with `DATABASE_URL`
   from `.env.local`), then `… import --in dump.json --target production`, then
   `… verify --in dump.json --target production`. Every table must show ✓ (row counts + checksums).
6. DNS: note the current record (`tally` CNAME `6e36ec258c8b01fb.vercel-dns-017.com`, DNS-only, ID
   `bbc0f00c33e4bbd269b363ee10265610`). Delete **only that record**, not the `send.tally`,
   `rsend.tally` or `resend._domainkey.tally` Resend records.
7. Add `domains: ["tally.example.com"]` and redeploy: `TALLY_VERIFY_URL=https://tally.example.com
   pnpm deploy:production --secrets-file <file> --skip-agent`. This creates the proxied record and
   certificate, and the script checks the live installer.
8. Zone `example.com`: Rules → Transform Rules → Managed Transforms → enable "Add visitor
   location headers" (city and region on the device-approval page). Security → WAF → Rate limiting
   rule from §5.
9. Final delta: if Vercel wrote to Neon after step 5 (only possible once Neon is reachable), re-run
   export → import (`INSERT OR IGNORE` adds missing rows) → verify.
10. Verify: `BASE_URL=https://tally.example.com node scripts/smoke-pages.mjs`. Then by hand: sign in
    with GitHub, a magic link, and a password; enable push on /dashboard/alerts and trigger one;
    `tally login` on one machine; check the next hourly sync lands. Watch
    `pnpm exec cf observability tail --worker tally` for errors and the CPU outcome.
11. Keep Vercel and Neon untouched for at least 7 days. Revert `vercel.json` `ignoreCommand` only if
    you want Vercel to build again.

**Rollback** (any time in those 7 days): in `cloudflare.config.ts` remove `domains` and redeploy (or
dashboard → Worker → Settings → Domains → remove). Then recreate the DNS record `tally` CNAME
`6e36ec258c8b01fb.vercel-dns-017.com`, proxy **off**. Vercel's production deployment was never
changed. Data written on Cloudflare after cutover would need a reverse export if you roll back
after real use.
