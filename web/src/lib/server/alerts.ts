// Alert evaluation — runs after every ingest for that user (Vercel Hobby has daily crons only).
import { sql } from "drizzle-orm";
import { queryRows, num, numOrNull, toDate } from "./db-util";
import { getSpend, type CostBasis, type SpendScope } from "./metrics";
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
  hidden: boolean | null;
};

export type FiredAlert = { ruleId: string; periodKey: string; threshold: number; value: number; message: string };

function pgArray(v: unknown): string[] {
  if (Array.isArray(v)) return v.map(String);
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

/** Insert alert_events for the given thresholds; returns those that were new (unique index dedupes). */
async function recordEvents(
  userId: string,
  ruleId: string,
  periodKey: string,
  crossed: number[],
  value: number,
  message: (t: number) => string,
): Promise<number[]> {
  if (!crossed.length) return [];
  const payload = crossed.map((t) => ({ threshold: t, message: message(t) }));
  const rows = await queryRows<{ threshold: number }>(sql`
    INSERT INTO alert_events (rule_id, user_id, period_key, threshold, value, message)
    SELECT ${ruleId}::uuid, ${userId}, ${periodKey}, r.threshold, ${value}, r.message
    FROM jsonb_to_recordset(${JSON.stringify(payload)}::jsonb) AS r(threshold int, message text)
    ON CONFLICT (rule_id, period_key, threshold) DO NOTHING
    RETURNING threshold`);
  return rows.map((r) => Number(r.threshold)).sort((a, b) => a - b);
}

export async function evaluateAlerts(userId: string, opts: { now?: Date } = {}): Promise<FiredAlert[]> {
  const now = opts.now ?? new Date();
  const rules = await queryRows<RuleRow>(sql`
    SELECT id, kind, name, scope, scope_value, period, amount_usd, cost_basis, "window", threshold_pct, channels
    FROM alert_rules WHERE user_id = ${userId} AND enabled = true`);
  if (!rules.length) return [];

  const [settings, users] = await Promise.all([
    getUserSettings(userId),
    queryRows<{ id: string; email: string }>(sql`SELECT id, email FROM "user" WHERE id = ${userId}`),
  ]);
  const user = users[0];
  if (!user) return [];

  const fired: FiredAlert[] = [];
  const notifications: { channels: string[]; n: Notification }[] = [];
  const spendCache = new Map<string, Promise<number>>();
  let snapshots: SnapshotRow[] | null = null;

  for (const rule of rules) {
    try {
      const ths = thresholds(rule.threshold_pct);
      const channels = pgArray(rule.channels);
      if (!ths.length) continue;

      if (rule.kind === "spend") {
        const amount = num(rule.amount_usd);
        if (amount <= 0) continue;
        const period = (["day", "week", "month"].includes(rule.period ?? "") ? rule.period : "month") as Period;
        const range = periodRange(period, now, settings.timezone);
        const scope = (["all", "provider", "account", "device"].includes(rule.scope) ? rule.scope : "all") as SpendScope;
        const basis: CostBasis = rule.cost_basis === "real" ? "real" : "api_equiv";
        const ck = [scope, rule.scope_value, basis, period].join("|");
        let p = spendCache.get(ck);
        if (!p) {
          p = getSpend(userId, {
            from: range.start,
            to: range.end,
            scope,
            scopeValue: rule.scope_value,
            basis,
            timezone: settings.timezone,
            now,
          });
          spendCache.set(ck, p);
        }
        const value = await p;
        const pct = (value / amount) * 100;
        const crossed = ths.filter((t) => pct >= t);
        const name = rule.name || `${period === "day" ? "Daily" : period === "week" ? "Weekly" : "Monthly"} budget`;
        const msg = (t: number) =>
          `${name}: ${t}% reached — ${usd(value)} of ${usd(amount)} ${periodLabel[period]} (${basis === "real" ? "real spend" : "API-equivalent"})`;
        const fresh = await recordEvents(userId, String(rule.id), range.key, crossed, value, msg);
        for (const t of fresh) fired.push({ ruleId: String(rule.id), periodKey: range.key, threshold: t, value, message: msg(t) });
        if (fresh.length) {
          const top = fresh[fresh.length - 1]!;
          notifications.push({
            channels,
            n: { title: `Tally: ${name} at ${top}%`, body: msg(top), url: "/dashboard/alerts", tag: `rule-${rule.id}` },
          });
        }
      } else if (rule.kind === "limit") {
        if (!snapshots) {
          snapshots = await queryRows<SnapshotRow>(sql`
            SELECT s.provider, s.account_key, s.provider_account_id, s.device_id, s."window", s.label,
                   s.used_percent, s.used, s."limit", s.resets_at, pa.label AS account_label, pa.hidden
            FROM limit_snapshots s LEFT JOIN provider_accounts pa ON pa.id = s.provider_account_id
            WHERE s.user_id = ${userId}`);
        }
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
          let pct = numOrNull(s.used_percent);
          if (pct === null) {
            const used = numOrNull(s.used);
            const lim = numOrNull(s.limit);
            if (used !== null && lim !== null && lim > 0) pct = (used / lim) * 100;
          }
          if (pct === null) continue;
          const resets = toDate(s.resets_at);
          // Round reset time to the hour so jittery "resets in N s" sources don't re-fire.
          const resetKey = resets
            ? new Date(Math.round(resets.getTime() / 3600_000) * 3600_000).toISOString()
            : localDateKey(now, settings.timezone);
          const periodKey = `${s.provider}:${s.account_key}:${s.window}@${resetKey}`;
          const crossed = ths.filter((t) => pct! >= t);
          const what = `${s.provider} ${s.label || s.window}${s.account_label ? ` (${s.account_label})` : ""}`;
          const msg = (t: number) =>
            `${rule.name ? `${rule.name}: ` : ""}${what} is at ${pct!.toFixed(0)}% (≥ ${t}%)${resets ? ` — resets ${resets.toISOString().replace(".000Z", "Z")}` : ""}`;
          const fresh = await recordEvents(userId, String(rule.id), periodKey, crossed, pct, msg);
          for (const t of fresh) fired.push({ ruleId: String(rule.id), periodKey, threshold: t, value: pct, message: msg(t) });
          if (fresh.length) {
            const top = fresh[fresh.length - 1]!;
            notifications.push({
              channels,
              n: {
                title: `Tally: ${what} at ${pct.toFixed(0)}%`,
                body: msg(top),
                url: "/dashboard/limits",
                tag: `limit-${s.provider}-${s.account_key}-${s.window}`,
              },
            });
          }
        }
      }
    } catch (e) {
      console.error("[alerts] rule failed", rule.id, e instanceof Error ? e.message : e);
    }
  }

  await Promise.all(notifications.map((x) => notifyUser(user, settings, x.channels, x.n)));
  return fired;
}
