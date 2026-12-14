// Tests for web/src/lib/server/**.
//   Unit (no DB):        pnpm dlx tsx --test scripts/test-server.mts
//   + DB integration:    TALLY_DB_TESTS=1 pnpm dlx tsx --test scripts/test-server.mts
// DB tests run against DATABASE_URL from .env.local, create a throwaway user and delete it (cascade) at the end.
import { test } from "node:test";
import assert from "node:assert/strict";
import { config } from "dotenv";

config({ path: ".env.local", quiet: true });
if (!process.env.DATABASE_URL) process.env.DATABASE_URL = "postgres://u:p@localhost/none"; // unit tests only

const tokens = await import("../src/lib/server/tokens");
const time = await import("../src/lib/server/time");
const ingest = await import("../src/lib/server/ingest");
const csv = await import("../src/lib/server/csv");

test("user codes + tokens", () => {
  for (let i = 0; i < 200; i++) {
    const c = tokens.generateUserCode();
    assert.match(c, /^[BCDFGHJKLMNPQRSTVWXZ]{4}-[BCDFGHJKLMNPQRSTVWXZ]{4}$/);
    assert.equal(tokens.normalizeUserCode(c.toLowerCase().replace("-", " ")), c);
  }
  assert.equal(tokens.normalizeUserCode("ABCD-EFGH"), null); // vowels not in alphabet
  assert.equal(tokens.normalizeUserCode("BCDF"), null);
  const t = tokens.generateDeviceToken();
  assert.ok(tokens.looksLikeDeviceToken(t), t);
  assert.equal(t.length, 47);
  assert.equal(tokens.sha256Hex("abc"), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
});

test("all time: month / year bars, zoom and bar-size switch", async () => {
  const { resolvePeriod, periodParams, zoomCrumbs } = await import("../src/lib/data/period");
  const now = new Date("2026-12-13T18:00:00Z");
  const tz = "America/Chicago";
  const all = (sp: Record<string, string>, firstDay = "2025-10-20") => resolvePeriod({ p: "all", ...sp }, tz, now, { firstDay });

  // Whole history: one bar per month, switchable to year or day.
  const a = all({});
  assert.equal(a.granularity, "month");
  assert.deepEqual(a.byOptions, ["year", "month", "day"]);
  assert.equal(a.buckets[0], "2025-10");
  assert.equal(a.buckets.at(-1), "2026-12");
  assert.equal(a.buckets.length, 15);
  assert.equal(a.todayKey, "2026-12");
  assert.deepEqual(all({ by: "year" }).buckets, ["2025", "2026"]);
  assert.equal(all({ by: "day" }).buckets.length, 420);
  assert.equal(all({ by: "hour" }).granularity, "month"); // not offered here
  assert.equal(all({}, "2021-01-05").granularity, "year"); // past three years: per year
  assert.deepEqual(periodParams(all({ by: "year" })), { p: "all", by: "year" });
  assert.deepEqual(periodParams(a), { p: "all" });

  // Zoom into a year: the part of the history inside it, per month.
  const y = all({ z: "2025" });
  assert.equal(y.zoom, "2025");
  assert.equal(y.fromDay, "2025-10-20");
  assert.equal(y.toDay, "2025-12-31");
  assert.deepEqual(y.buckets, ["2025-10", "2025-11", "2025-12"]);
  assert.deepEqual(y.byOptions, ["month", "day"]);
  assert.equal(y.label, "2025");
  assert.equal(y.from.toISOString(), "2025-10-20T05:00:00.000Z");
  assert.equal(y.to.toISOString(), "2026-01-01T06:00:00.000Z");

  // Zoom into a month: per day, clamped to today; into a day: per hour.
  const m = all({ z: "2026-12" });
  assert.equal(m.granularity, "day");
  assert.deepEqual(m.byOptions, []);
  assert.equal(m.fromDay, "2026-12-01");
  assert.equal(m.toDay, "2026-12-13");
  assert.equal(m.label, "December 2026");
  assert.equal(all({ z: "2026-12", by: "month" }).granularity, "day");
  const d = all({ z: "2026-11-05" });
  assert.equal(d.granularity, "hour");
  assert.equal(d.buckets.length, 24);
  assert.equal(d.label, "November 5, 2026");
  assert.deepEqual(zoomCrumbs(d.zoom).map((c) => c.zoom), [null, "2026", "2026-11", "2026-11-05"]);
  assert.deepEqual(periodParams(d), { p: "all", z: "2026-11-05" });

  // Bad or out-of-history zooms fall back to the whole history; other periods ignore z.
  for (const z of ["2024", "2027-01", "2026-13", "2026-02-30", "x", "2026-1"]) assert.equal(all({ z }).zoom, null, z);
  const p30 = resolvePeriod({ p: "30d", z: "2026", by: "month" }, tz, now);
  assert.equal(p30.zoom, null);
  assert.equal(p30.granularity, "day");
  assert.deepEqual(p30.byOptions, []);

  // A history inside one month has nothing coarser to show.
  const short = all({}, "2026-12-02");
  assert.equal(short.granularity, "day");
  assert.deepEqual(short.byOptions, []);
});

test("periodRange in timezones", () => {
  const now = new Date("2026-10-26T03:30:00Z"); // Sunday 22:30 in Chicago (CDT), Monday in UTC
  const d = time.periodRange("day", now, "America/Chicago");
  assert.equal(d.key, "2026-10-25");
  assert.equal(d.start.toISOString(), "2026-10-25T05:00:00.000Z");
  assert.equal(d.end.toISOString(), "2026-10-26T05:00:00.000Z");
  const w = time.periodRange("week", now, "America/Chicago");
  assert.equal(w.key, "2026-W43");
  assert.equal(w.start.toISOString(), "2026-10-19T05:00:00.000Z");
  const wu = time.periodRange("week", now, "UTC");
  assert.equal(wu.key, "2026-W44");
  assert.equal(wu.start.toISOString(), "2026-10-26T00:00:00.000Z");
  const m = time.periodRange("month", new Date("2026-11-15T12:00:00Z"), "America/Chicago");
  assert.equal(m.key, "2026-11");
  assert.equal(m.start.toISOString(), "2026-11-01T05:00:00.000Z"); // CDT until Nov 1 07:00Z
  assert.equal(m.end.toISOString(), "2026-12-01T06:00:00.000Z"); // CST
  assert.equal(time.safeTimeZone("Not/AZone"), "UTC");
  const days = time.daysInRange(new Date("2026-10-30T00:00:00Z"), new Date("2026-11-03T00:00:00Z"), "America/Chicago");
  assert.deepEqual(
    days.map((x) => x.key),
    ["2026-10-29", "2026-10-30", "2026-10-31", "2026-11-01", "2026-11-02"],
  );
  assert.equal(days[3]!.end.getTime() - days[3]!.start.getTime(), 25 * 3600_000); // DST end day
});

test("parseIngest: lenient rows, dedupe, privacy basename, hour truncation", () => {
  const r = ingest.parseIngest(
    {
      agent_version: "0.1.0",
      device: { hostname: "h" },
      accounts: [{ provider: "Claude", account_key: "k1", label: "me@x.com", billing_mode: "subscription", plan_monthly_usd: 200 }],
      usage: [
        { provider: "claude", account_key: "k1", model: "m", project: "/Users/me/secret/Tally", hour: "2026-10-26T15:42:00Z", input_tokens: 1, cost_usd: 1 },
        { provider: "claude", account_key: "k1", model: "m", project: "Tally", hour: "2026-10-26T15:00:00Z", input_tokens: 2, cost_usd: 2 },
        { provider: "claude", hour: "nope" },
        { provider: "claude", hour: "2026-10-26T15:00:00Z", input_tokens: -5 },
        { provider: "claude", hour: "2099-01-01T00:00:00Z" },
      ],
      limits: [{ provider: "claude", account_key: "k1", window: "session", used_percent: 42.5, resets_at: "2026-10-26T18:00:00Z" }, { window: "x" }],
    },
    new Date("2026-10-26T16:00:00Z"),
  );
  assert.ok(r.ok);
  if (!r.ok) return;
  assert.equal(r.data.accounts[0]!.provider, "claude");
  assert.equal(r.data.usage.length, 1);
  assert.equal(r.data.usage[0]!.project, "Tally");
  assert.equal(r.data.usage[0]!.hour, "2026-10-26T15:00:00.000Z");
  assert.equal(r.data.usage[0]!.input_tokens, 3); // same key after basename/hour truncation: summed
  assert.deepEqual(r.data.rejected, { accounts: 0, usage: 3, limits: 1 });
  assert.equal(ingest.parseIngest({ usage: "x" }).ok, false);
  assert.equal(ingest.parseIngest({ usage: new Array(5001).fill({}) }).ok, false);
  const imp = ingest.implicitAccounts({ ...r.data, accounts: [], usage: [{ ...r.data.usage[0]!, account_key: "" }] });
  assert.equal(imp.find((a) => a.account_key === "")!.label, "Claude (unknown account)");
});

test("parseIngest: free share from the raw name, $0 rows priced from the table", () => {
  const price = (provider: string, model: string) =>
    model === "muse-ember-1.1" ? { input: 1e-6, output: 2e-6 } : model === "deepseek-v4.1-flash" ? { input: 1e-6, output: 1e-6 } : null;
  const hour = "2026-12-09T15:00:00Z";
  const r = ingest.parseIngest(
    {
      usage: [
        { provider: "opencode", model: "muse-ember-1.1-free", hour, input_tokens: 1000, output_tokens: 500 },
        { provider: "opencode", model: "deepseek-v4.1-flash-free", hour, input_tokens: 1000, cost_usd: 0 },
        { provider: "opencode", model: "cline-pass/deepseek-v4.1-flash-1017", hour, input_tokens: 3000, cost_usd: 0.5 },
        { provider: "opencode", model: "iceman-free", hour, input_tokens: 10 },
        { provider: "opencode", model: "claude-opus-5-5", hour, input_tokens: 10 },
      ],
    },
    new Date("2026-12-09T16:00:00Z"),
    price,
  );
  assert.ok(r.ok);
  if (!r.ok) return;
  const by = Object.fromEntries(r.data.usage.map((u) => [u.model, u]));
  assert.equal(by["muse-ember-1.1"]!.cost_usd, 0.002);
  assert.equal(by["muse-ember-1.1"]!.free_cost_usd, 0.002);
  assert.equal(by["muse-ember-1.1"]!.free_tokens, 1500);
  // Free and paid variants merge into one row that keeps the free part apart.
  assert.equal(by["deepseek-v4.1-flash"]!.input_tokens, 4000);
  assert.equal(by["deepseek-v4.1-flash"]!.free_tokens, 1000);
  assert.ok(Math.abs(by["deepseek-v4.1-flash"]!.cost_usd - 0.501) < 1e-9);
  assert.ok(Math.abs(by["deepseek-v4.1-flash"]!.free_cost_usd - 0.001) < 1e-9);
  // Unpriced free model: free tokens, no value. Paid model the table lacks: untouched.
  assert.deepEqual([by["iceman"]!.cost_usd, by["iceman"]!.free_tokens], [0, 10]);
  assert.deepEqual([by["claude-opus-5-5"]!.cost_usd, by["claude-opus-5-5"]!.free_tokens], [0, 0]);
});

test("csv escaping", () => {
  assert.equal(csv.csvCell('a,"b"'), '"a,""b"""');
  assert.equal(csv.csvCell("=cmd()"), "'=cmd()");
  assert.equal(csv.csvCell("-1.5"), "-1.5");
  assert.equal(csv.toCsv(["a", "b"], [[1, null]]), "a,b\r\n1,\r\n");
});

const dbTests = process.env.TALLY_DB_TESTS === "1";

test("DB integration: device flow, ingest, spend, alerts, csv", { skip: !dbTests }, async () => {
  const { sql } = await import("drizzle-orm");
  const { queryRows } = await import("../src/lib/server/db-util");
  const flow = await import("../src/lib/server/device-flow");
  const metrics = await import("../src/lib/server/metrics");
  const alerts = await import("../src/lib/server/alerts");
  const userId = `test_${tokens.randomUrlToken(9)}`;
  await queryRows(sql`INSERT INTO "user" (id, name, email) VALUES (${userId}, 'Test', ${`${userId}@example.test`})`);
  try {
    // device flow
    const s = await flow.startDeviceCode({ hostname: "test-host", os: "darwin", arch: "arm64", agent_version: "0.1.0" });
    assert.equal((await flow.pollDeviceCode(s.deviceCode)).status, 428);
    assert.equal((await flow.pollDeviceCode("nope")).status, 400);
    const info = await flow.lookupDeviceCode(s.userCode.toLowerCase());
    assert.equal(info?.hostname, "test-host");
    const ap = await flow.approveDeviceCode(userId, s.userCode);
    assert.ok(ap.ok, JSON.stringify(ap));
    const again = await flow.approveDeviceCode(userId, s.userCode);
    assert.deepEqual(again, { ok: false, error: "already_used" });
    const p = await flow.pollDeviceCode(s.deviceCode);
    assert.equal(p.status, 200);
    if (p.status !== 200 || !ap.ok) return;
    assert.ok(tokens.looksLikeDeviceToken(p.token));
    assert.equal(p.deviceId, ap.deviceId);
    assert.equal((await flow.pollDeviceCode(s.deviceCode)).status, 410);
    const stored = await queryRows<{ token_plain: string | null; status: string }>(
      sql`SELECT token_plain, status FROM device_codes WHERE device_code = ${s.deviceCode}`,
    );
    assert.deepEqual(stored[0], { token_plain: null, status: "consumed" });
    const dev = await queryRows<{ token_hash: string }>(sql`SELECT token_hash FROM devices WHERE id = ${ap.deviceId}::uuid`);
    assert.equal(dev[0]!.token_hash, tokens.sha256Hex(p.token));
    const s2 = await flow.startDeviceCode({});
    assert.deepEqual(await flow.denyDeviceCode(userId, s2.userCode), { ok: true });
    assert.equal((await flow.pollDeviceCode(s2.deviceCode)).status, 403);

    // ingest (5000 rows) twice → idempotent
    const now = new Date();
    const hour0 = Math.floor(now.getTime() / 3600_000) * 3600_000;
    const usage = Array.from({ length: 5000 }, (_, i) => ({
      provider: i % 2 ? "claude" : "openai",
      account_key: i % 2 ? "acc1" : "",
      model: `m${i}`,
      project: `p${i % 5}`,
      hour: new Date(hour0 - (i % 48) * 3600_000).toISOString(),
      source: "local_log",
      input_tokens: 10,
      output_tokens: 5,
      requests: 1,
      cost_usd: 0.01,
    }));
    const payload = {
      agent_version: "0.1.1",
      device: { hostname: "test-host", os: "darwin", arch: "arm64" },
      accounts: [{ provider: "claude", account_key: "acc1", label: "me@x.com", plan_name: "Max", billing_mode: "subscription", plan_monthly_usd: 200 }],
      usage,
      limits: [{ provider: "claude", account_key: "acc1", window: "session", label: "5-hour", used_percent: 85.5, unit: "percent", resets_at: new Date(hour0 + 3 * 3600_000).toISOString() }],
    };
    const parsed = ingest.parseIngest(payload);
    assert.ok(parsed.ok);
    if (!parsed.ok) return;
    const t0 = Date.now();
    await ingest.applyIngest(userId, ap.deviceId, parsed.data);
    const t1 = Date.now();
    await ingest.applyIngest(userId, ap.deviceId, parsed.data);
    console.log(`    ingest of ${parsed.data.usage.length} rows: ${t1 - t0}ms (repeat ${Date.now() - t1}ms)`);
    const cnt = await queryRows<{ n: string; cost: string }>(
      sql`SELECT count(*)::text AS n, sum(cost_usd)::text AS cost FROM usage_hourly WHERE user_id = ${userId}`,
    );
    assert.equal(Number(cnt[0]!.n), parsed.data.usage.length);
    const hist = await queryRows(sql`SELECT 1 FROM limit_history WHERE user_id = ${userId}`);
    assert.equal(hist.length, 1, "history appended only on change");
    const accs = await queryRows<{ account_key: string; label: string; billing_mode: string }>(
      sql`SELECT account_key, label, billing_mode FROM provider_accounts WHERE user_id = ${userId} ORDER BY provider`,
    );
    assert.deepEqual(accs.map((a) => a.label), ["me@x.com", "OpenAI (unknown account)"]);

    // user_edited is respected
    await queryRows(sql`UPDATE provider_accounts SET label = 'Mine', plan_monthly_usd = 100, user_edited = true WHERE user_id = ${userId} AND provider = 'claude'`);
    await ingest.applyIngest(userId, ap.deviceId, { ...parsed.data, usage: [], limits: [] });
    const edited = await queryRows<{ label: string; plan_monthly_usd: string }>(
      sql`SELECT label, plan_monthly_usd FROM provider_accounts WHERE user_id = ${userId} AND provider = 'claude'`,
    );
    assert.equal(edited[0]!.label, "Mine");
    assert.equal(Number(edited[0]!.plan_monthly_usd), 100);

    // spend
    const from = new Date(hour0 - 48 * 3600_000);
    const to = new Date(hour0 + 3600_000);
    const fixedNow = new Date();
    const totals = await metrics.getSpendTotals(userId, { from, to, now: fixedNow });
    assert.ok(Math.abs(totals.apiEquivUsd - 50) < 1e-6, String(totals.apiEquivUsd));
    // claude account: subscription $100/mo since first usage 47h ago → ~ 100*12/365 * 47/24 (+ partial)
    assert.ok(totals.subscriptionUsd > 5 && totals.subscriptionUsd < 7, String(totals.subscriptionUsd));
    assert.equal(totals.apiBilledUsd, 0);
    const devSpend = await metrics.getSpend(userId, { from, to, scope: "device", scopeValue: ap.deviceId, basis: "real", now: fixedNow });
    console.log("    totals", JSON.stringify(totals), "device real", devSpend);
    assert.ok(Math.abs(devSpend - totals.realUsd) < 1e-6);
    const daily = await metrics.getDailySpend(userId, { from, to, timezone: "America/Chicago" });
    assert.ok(Math.abs(daily.reduce((s, d) => s + d.apiEquivUsd, 0) - 50) < 1e-6);
    const byProv = await metrics.getSpendByProvider(userId, { from, to });
    assert.deepEqual(byProv.map((x) => x.provider).sort(), ["claude", "openai"]);

    // alerts
    await queryRows(sql`INSERT INTO alert_rules (user_id, kind, name, scope, period, amount_usd, cost_basis, threshold_pct, channels)
      VALUES (${userId}, 'spend', 'Test budget', 'all', 'month', 10, 'api_equiv', '{50,80,100}', '{}')`);
    await queryRows(sql`INSERT INTO alert_rules (user_id, kind, name, scope, scope_value, "window", threshold_pct, channels)
      VALUES (${userId}, 'limit', '', 'provider', 'claude', 'session', '{80,95}', '{email,push}')`);
    const fired = await alerts.evaluateAlerts(userId);
    const kinds = fired.map((f) => f.threshold).sort((a, b) => a - b);
    assert.deepEqual(kinds, [50, 80, 80, 100], JSON.stringify(fired)); // spend 50/80/100 + limit 85.5% ≥ 80
    assert.equal((await alerts.evaluateAlerts(userId)).length, 0, "no repeats");

    // weekly summary (previous ISO week)
    const { buildWeeklySummary } = await import("../src/lib/server/summary");
    const ws = await buildWeeklySummary(userId);
    assert.match(ws.subject, /^Tally weekly summary — \d{4}-W\d{2}:/);
    assert.ok(ws.text.includes("API-equivalent:"));

    // csv
    const out = await csv.buildUsageCsv(userId, { from, to, group: "day", timezone: "UTC" });
    assert.ok(out.rows > 0);
    assert.ok(out.csv.startsWith("period_start,device,provider,account"));
  } finally {
    await queryRows(sql`DELETE FROM device_codes WHERE user_id = ${userId} OR (hostname = 'test-host' AND user_id IS NULL)`);
    await queryRows(sql`DELETE FROM "user" WHERE id = ${userId}`);
  }
});
