// Alert evaluation — runs after ingest for that user, at most once per ALERT_EVAL_INTERVAL_MS
// (Vercel Hobby has daily crons only).
import { sql } from "drizzle-orm";
import { queryRows, num, numOrNull, toDate } from "./db-util";
import { inList, jsonRecords } from "./sql";
import { getSpendByAccount, getSpendTotals, type AccountSpend, type CostBasis, type SpendScope, type SpendTotals } from "./metrics";
import { rateLimit } from "./rate-limit";
import { limitUsedPercent } from "@/lib/limit-math";
import { limitResetKey } from "./alert-keys";
import { notifyUser, type Notification } from "./notify";
import { getUserSettings } from "./settings";
import { periodRange, type Period, localDateKey } from "./time";

type RuleRow = {
  id: string;
  kind: string;
  name: string;
  scope: string;
  scope_value: string | null;
  period: string | null;
  amount_usd: string | number | null;
  cost_basis: string;
  window: string | null;
  threshold_pct: number[] | string;
  channels: string[] | string;
};

type SnapshotRow = {
  provider: string;
  account_key: string;
  provider_account_id: string | null;
  device_id: string | null;
  window: string;
  label: string;
  used_percent: string | number | null;
  used: string | number | null;
  limit: string | number | null;
  resets_at: string | Date | null;
  account_label: string | null;
  hidden: number | boolean | null;
};

export type FiredAlert = { ruleId: string; periodKey: string; threshold: number; value: number; message: string };

/** A list column: JSON array text (D1), a JS array, or a legacy Postgres `{a,b}` literal. */
function pgArray(v: unknown): string[] {
  if (Array.isArray(v)) return v.map(String);
  if (typeof v === "string" && v.trim().startsWith("[")) {
    try {
      const a: unknown = JSON.parse(v);
      return Array.isArray(a) ? a.map(String) : [];
    } catch {
      return [];
    }
  }
  if (typeof v === "string") {
    const s = v.replace(/^\{|\}$/g, "");
    return s ? s.split(",").map((x) => x.replace(/^"|"$/g, "")) : [];
  }
  return [];
}

function thresholds(v: unknown): number[] {
  const t = pgArray(v)
    .map(Number)
    .filter((n) => Number.isFinite(n) && n > 0);
  return [...new Set(t)].sort((a, b) => a - b);
}

const usd = (n: number) => `$${n.toFixed(2)}`;
const periodLabel: Record<Period, string> = { day: "today", week: "this week", month: "this month" };

type Candidate = { threshold: number; message: string };
/** One (rule, period) whose thresholds were crossed; notified with its highest fresh threshold. */
type Pending = {
  ruleId: string;
  periodKey: string;
  value: number;
  channels: string[];
  crossed: Candidate[];
  notification: (top: number) => Notification;
};

const INSERT_CHUNK = 500;

/**
 * Insert alert_events for every pending (rule, period, threshold) in one statement per
 * INSERT_CHUNK rows (normally exactly one). The unique index dedupes; RETURNING gives the rows
 * that were new, keyed `${ruleId}|${periodKey}|${threshold}`.
 */
async function recordEvents(userId: string, pending: Pending[]): Promise<Set<string>> {
  const seen = new Set<string>();
  const payload: { rule_id: string; period_key: string; threshold: number; value: number; message: string }[] = [];
  for (const p of pending)
    for (const c of p.crossed) {
      const k = `${p.ruleId}|${p.periodKey}|${c.threshold}`;
      if (seen.has(k)) continue;
      seen.add(k);
      payload.push({ rule_id: p.ruleId, period_key: p.periodKey, threshold: c.threshold, value: p.value, message: c.message });
    }
  const fresh = new Set<string>();
  for (let i = 0; i < payload.length; i += INSERT_CHUNK) {
    const rows = await queryRows<{ rule_id: string; period_key: string; threshold: number }>(sql`
      INSERT INTO alert_events (rule_id, user_id, period_key, threshold, value, message)
      SELECT r.rule_id, ${userId}, r.period_key, r.threshold, r.value, r.message
      FROM ${jsonRecords(payload.slice(i, i + INSERT_CHUNK), ["rule_id", "period_key", "threshold", "value", "message"])} r
      WHERE true
      ON CONFLICT (rule_id, period_key, threshold) DO NOTHING
      RETURNING rule_id, period_key, threshold`);
    for (const r of rows) fresh.add(`${r.rule_id}|${r.period_key}|${Number(r.threshold)}`);
  }
  return fresh;
}

/** Existing limit-alert keys of these rules whose window has not reset yet (for limitResetKey). */
async function openLimitKeys(ruleIds: string[], now: Date): Promise<Map<string, string[]>> {
  const out = new Map<string, string[]>();
  if (!ruleIds.length) return out;
  // ISO timestamps compare correctly as text; keep keys whose reset (the part after the last
  // '@') is at most a day old. SQLite has no regex, so the suffix test runs here.
  const since = new Date(now.getTime() - 86_400_000).toISOString();
  const rows = (
    await queryRows<{ rule_id: string; period_key: string }>(sql`
      SELECT DISTINCT rule_id, period_key FROM alert_events
      WHERE rule_id IN ${inList(ruleIds)} AND period_key LIKE '%@%'`)
  ).filter((r) => r.period_key.slice(r.period_key.lastIndexOf("@") + 1) >= since);
  for (const r of rows) {
    const a = out.get(r.rule_id) ?? [];
    a.push(r.period_key);
    out.set(r.rule_id, a);
  }
  return out;
}

/**
 * Evaluation reads the user's whole current state (not the ingest delta), so skipping a run
 * loses nothing: the next evaluation sees everything ingested since. One per user per window.
 */
export const ALERT_EVAL_INTERVAL_MS = 60_000;

/**
 * evaluateAlerts at most once per user per ALERT_EVAL_INTERVAL_MS (shared limiter, so
 * every instance and device counts). Returns null when throttled; the next ingest after
 * the window re-evaluates with all data, so alerts fire within about one sync interval.
 */
export async function evaluateAlertsThrottled(userId: string): Promise<FiredAlert[] | null> {
  const gate = await rateLimit(`alerts-eval:${userId}`, 1, ALERT_EVAL_INTERVAL_MS);
  if (!gate.ok) return null;
  return evaluateAlerts(userId);
}

const round6 = (n: number) => Math.round(n * 1e6) / 1e6;

export async function evaluateAlerts(userId: string, opts: { now?: Date } = {}): Promise<FiredAlert[]> {
  const now = opts.now ?? new Date();
  const rules = await queryRows<RuleRow>(sql`
    SELECT id, kind, name, scope, scope_value, period, amount_usd, cost_basis, "window", threshold_pct, channels
    FROM alert_rules WHERE user_id = ${userId} AND enabled = 1`);
  if (!rules.length) return [];

  const [settings, users] = await Promise.all([
    getUserSettings(userId),
    queryRows<{ id: string; email: string }>(sql`SELECT id, email FROM "user" WHERE id = ${userId}`),
  ]);
  const user = users[0];
  if (!user) return [];

  const pending: Pending[] = [];
  // Spend passes shared between rules. A pass (metrics compute) yields both cost bases, and an
  // account's cells don't depend on other accounts, so every all/provider rule of a period is
  // answered from one per-account pass; account/device scopes get one pass per
  // (scope, value, period). Before: one pass per distinct (scope, value, basis, period).
  const byAccount = new Map<Period, Promise<AccountSpend[]>>();
  const totals = new Map<string, Promise<SpendTotals>>();
  const spendFor = async (
    scope: SpendScope,
    scopeValue: string | null,
    period: Period,
    range: { start: Date; end: Date },
    basis: CostBasis,
  ): Promise<number> => {
    const base = { from: range.start, to: range.end, timezone: settings.timezone, now };
    const pick = (t: SpendTotals) => (basis === "real" ? t.realUsd : t.apiEquivUsd);
    if (scope === "all" || (scope === "provider" && scopeValue)) {
      let p = byAccount.get(period);
      if (!p) byAccount.set(period, (p = getSpendByAccount(userId, base)));
      const accounts = (await p).filter((a) => scope === "all" || a.provider === scopeValue);
      return round6(accounts.reduce((s, a) => s + pick(a), 0));
    }
    const k = [scope, scopeValue, period].join("|");
    let p = totals.get(k);
    if (!p) totals.set(k, (p = getSpendTotals(userId, { ...base, scope, scopeValue })));
    return pick(await p);
  };
  const limitRuleIds = rules.filter((r) => r.kind === "limit").map((r) => String(r.id));
  // Both only needed for limit rules; fetched once, in parallel. A failure skips limit rules only.
  const [snapshots, openKeys] = limitRuleIds.length
    ? await Promise.all([
        queryRows<SnapshotRow>(sql`
          SELECT s.provider, s.account_key, s.provider_account_id, s.device_id, s."window", s.label,
                 s.used_percent, s.used, s."limit", s.resets_at, pa.label AS account_label, pa.hidden
          FROM limit_snapshots s LEFT JOIN provider_accounts pa ON pa.id = s.provider_account_id
          WHERE s.user_id = ${userId}`),
        openLimitKeys(limitRuleIds, now),
      ]).catch((e): [SnapshotRow[], Map<string, string[]>] => {
        console.error("[alerts] loading limit snapshots failed", e instanceof Error ? e.message : e);
        return [[], new Map()];
      })
    : [[] as SnapshotRow[], new Map<string, string[]>()];

  for (const rule of rules) {
    try {
      const ths = thresholds(rule.threshold_pct);
      const channels = pgArray(rule.channels);
      if (!ths.length) continue;
      const ruleId = String(rule.id);

      if (rule.kind === "spend") {
        const amount = num(rule.amount_usd);
        if (amount <= 0) continue;
        const period = (["day", "week", "month"].includes(rule.period ?? "") ? rule.period : "month") as Period;
        const range = periodRange(period, now, settings.timezone);
        const scope = (["all", "provider", "account", "device"].includes(rule.scope) ? rule.scope : "all") as SpendScope;
        const basis: CostBasis = rule.cost_basis === "real" ? "real" : "api_equiv";
        const value = await spendFor(scope, rule.scope_value, period, range, basis);
        const pct = (value / amount) * 100;
        const crossed = ths.filter((t) => pct >= t);
        if (!crossed.length) continue;
        const name = rule.name || `${period === "day" ? "Daily" : period === "week" ? "Weekly" : "Monthly"} budget`;
        const msg = (t: number) =>
          `${name}: ${t}% reached — ${usd(value)} of ${usd(amount)} ${periodLabel[period]} (${basis === "real" ? "real spend" : "API-equivalent"})`;
        pending.push({
          ruleId,
          periodKey: range.key,
          value,
          channels,
          crossed: crossed.map((t) => ({ threshold: t, message: msg(t) })),
          notification: (top) => ({ title: `Tally: ${name} at ${top}%`, body: msg(top), url: "/dashboard/alerts", tag: `rule-${rule.id}` }),
        });
      } else if (rule.kind === "limit") {
        for (const s of snapshots) {
          if (s.hidden) continue;
          if (rule.window && s.window !== rule.window) continue;
          if (rule.scope === "provider" && rule.scope_value && s.provider !== rule.scope_value) continue;
          if (
            rule.scope === "account" &&
            rule.scope_value &&
            String(s.provider_account_id) !== rule.scope_value &&
            s.account_key !== rule.scope_value
          )
            continue;
          if (rule.scope === "device" && rule.scope_value && String(s.device_id) !== rule.scope_value) continue;
          // Same rule as the Limits page: balances (used=null, limit=remaining) have no percent.
          const pct = limitUsedPercent({ usedPercent: numOrNull(s.used_percent), used: numOrNull(s.used), limit: numOrNull(s.limit) });
          if (pct === null) continue;
          const crossed = ths.filter((t) => pct >= t);
          if (!crossed.length) continue;
          const resets = toDate(s.resets_at);
          const periodKey = limitResetKey(
            `${s.provider}:${s.account_key}:${s.window}`,
            resets,
            localDateKey(now, settings.timezone),
            openKeys.get(ruleId) ?? [],
          );
          const what = `${s.provider} ${s.label || s.window}${s.account_label ? ` (${s.account_label})` : ""}`;
          const msg = (t: number) =>
            `${rule.name ? `${rule.name}: ` : ""}${what} is at ${pct.toFixed(0)}% (≥ ${t}%)${resets ? ` — resets ${resets.toISOString().replace(".000Z", "Z")}` : ""}`;
          pending.push({
            ruleId,
            periodKey,
            value: pct,
            channels,
            crossed: crossed.map((t) => ({ threshold: t, message: msg(t) })),
            notification: (top) => ({
              title: `Tally: ${what} at ${pct.toFixed(0)}%`,
              body: msg(top),
              url: "/dashboard/limits",
              tag: `limit-${s.provider}-${s.account_key}-${s.window}`,
            }),
          });
        }
      }
    } catch (e) {
      console.error("[alerts] rule failed", rule.id, e instanceof Error ? e.message : e);
    }
  }

  let fresh: Set<string>;
  try {
    fresh = pending.length ? await recordEvents(userId, pending) : new Set();
  } catch (e) {
    console.error("[alerts] recording events failed", e instanceof Error ? e.message : e);
    return [];
  }

  const fired: FiredAlert[] = [];
  const notifications: { channels: string[]; n: Notification }[] = [];
  for (const p of pending) {
    const isNew = p.crossed.filter((c) => fresh.has(`${p.ruleId}|${p.periodKey}|${c.threshold}`));
    for (const c of isNew)
      fired.push({ ruleId: p.ruleId, periodKey: p.periodKey, threshold: c.threshold, value: p.value, message: c.message });
    if (isNew.length) notifications.push({ channels: p.channels, n: p.notification(isNew[isNew.length - 1]!.threshold) });
  }

  await Promise.all(notifications.map((x) => notifyUser(user, settings, x.channels, x.n)));
  return fired;
}
