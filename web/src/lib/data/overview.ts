import { sql } from "drizzle-orm";
import { queryRows, num } from "@/lib/server/db-util";
import { getDailySpend, getSpendByAccount } from "@/lib/server/metrics";
import { accountDisplay, listAccounts, listDevices, type AccountRow } from "./common";
import { getLimits, type LimitItem } from "./limits";
import type { Period } from "./period";
import { providerName } from "./format";

export type Metric = "api" | "real" | "tokens";

/** Local day (YYYY-MM-DD) of the user's earliest usage row, or null if none. */
export async function firstUsageDay(userId: string, tz: string): Promise<string | null> {
  const rows = await queryRows<{ day: string | null }>(sql`
    SELECT to_char(min(hour) AT TIME ZONE ${tz}, 'YYYY-MM-DD') AS day
    FROM usage_hourly WHERE user_id = ${userId}`);
  return rows[0]?.day ?? null;
}

export type Totals = {
  apiUsd: number;
  realUsd: number;
  subscriptionUsd: number;
  apiBilledUsd: number;
  apiEstimatedUsd: number;
  tokens: number;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens: number;
  reasoningTokens: number;
  requests: number;
};

export type BreakdownRow = {
  key: string;
  label: string;
  sub?: string;
  apiUsd: number;
  realUsd: number | null;
  tokens: number;
  requests: number;
  share: number; // 0..1
  seriesIndex?: number;
};

export type ChartSeries = { key: string; label: string; index: number; total: number };
export type ChartData = {
  buckets: string[];
  granularity: "hour" | "day";
  series: ChartSeries[];
  values: number[][]; // [bucket][series]
  metric: Metric;
  currentBucket: string;
};

export type Overview = {
  totals: Totals;
  multiplier: number | null;
  chart: ChartData;
  byProvider: BreakdownRow[];
  byModel: BreakdownRow[];
  byMachine: BreakdownRow[];
  byAccount: BreakdownRow[];
  byProject: BreakdownRow[];
  limits: LimitItem[];
  deviceCount: number;
  hasAnyUsage: boolean;
  lastSeenAt: Date | null;
};

type Row = {
  bucket: string;
  provider: string;
  account_id: string | null;
  account_key: string;
  device_id: string;
  model: string;
  project: string;
  source: string;
  input: string | number;
  output: string | number;
  cache_read: string | number;
  cache_write: string | number;
  reasoning: string | number;
  requests: string | number;
  cost: string | number;
};

type Agg = { apiUsd: number; tokens: number; requests: number };
const agg = (): Agg => ({ apiUsd: 0, tokens: 0, requests: 0 });

const akey = (provider: string, accountKey: string) => `${provider}\u0000${accountKey}`;


export async function getOverview(
  userId: string,
  period: Period,
  tz: string,
  metric: Metric,
): Promise<Overview> {
  const fmt = period.granularity === "hour" ? `'YYYY-MM-DD"T"HH24'` : `'YYYY-MM-DD'`;
  const spendOpts = { from: period.from, to: period.to, timezone: tz };

  const [accounts, deviceRows, rows, spendByAccount, limits, anyUsage] =
    await Promise.all([
      listAccounts(userId),
      listDevices(userId),
      queryRows<Row>(sql`
        SELECT to_char(hour AT TIME ZONE ${tz}, ${sql.raw(fmt)}) AS bucket,
               provider, provider_account_id AS account_id, account_key, device_id::text AS device_id,
               model, project, source,
               sum(input_tokens) AS input, sum(output_tokens) AS output,
               sum(cache_read_tokens) AS cache_read, sum(cache_write_tokens) AS cache_write,
               sum(reasoning_tokens) AS reasoning, sum(requests) AS requests, sum(cost_usd) AS cost
        FROM usage_hourly
        WHERE user_id = ${userId}
          AND hour >= ${period.from.toISOString()}::timestamptz
          AND hour < ${period.to.toISOString()}::timestamptz
        GROUP BY 1, 2, 3, 4, 5, 6, 7, 8`),
      getSpendByAccount(userId, spendOpts),
      getLimits(userId),
      queryRows<{ x: number }>(sql`SELECT 1 AS x FROM usage_hourly WHERE user_id = ${userId} LIMIT 1`),
    ]);

  const accById = new Map<string, AccountRow>();
  const accByKey = new Map<string, AccountRow>();
  for (const a of accounts) {
    accById.set(a.id, a);
    accByKey.set(akey(a.provider, a.accountKey), a);
  }
  const resolveAcc = (r: Row) =>
    (r.account_id && accById.get(String(r.account_id))) || accByKey.get(akey(r.provider, r.account_key));

  // Which (account, local-day) cells have non-billing rows? Billing rows only count when none do.
  const hasLocal = new Set<string>();
  for (const r of rows) {
    if (r.source !== "billing_api") hasLocal.add(`${akey(r.provider, r.account_key)}|${r.bucket.slice(0, 10)}`);
  }

  const spendTotals = spendByAccount.reduce(
    (a, s) => ({
      apiEquivUsd: a.apiEquivUsd + s.apiEquivUsd,
      realUsd: a.realUsd + s.realUsd,
      subscriptionUsd: a.subscriptionUsd + s.subscriptionUsd,
      apiBilledUsd: a.apiBilledUsd + s.apiBilledUsd,
      apiEstimatedUsd: a.apiEstimatedUsd + s.apiEstimatedUsd,
    }),
    { apiEquivUsd: 0, realUsd: 0, subscriptionUsd: 0, apiBilledUsd: 0, apiEstimatedUsd: 0 },
  );

  const totals: Totals = {
    apiUsd: spendTotals.apiEquivUsd,
    realUsd: spendTotals.realUsd,
    subscriptionUsd: spendTotals.subscriptionUsd,
    apiBilledUsd: spendTotals.apiBilledUsd,
    apiEstimatedUsd: spendTotals.apiEstimatedUsd,
    tokens: 0,
    inputTokens: 0,
    outputTokens: 0,
    cacheReadTokens: 0,
    cacheWriteTokens: 0,
    reasoningTokens: 0,
    requests: 0,
  };

  const byProvider = new Map<string, Agg>();
  const byModel = new Map<string, Agg & { provider: string; model: string }>();
  const byMachine = new Map<string, Agg>();
  const byAccount = new Map<string, Agg & { acc: AccountRow | undefined; provider: string; accountKey: string }>();
  const byProject = new Map<string, Agg>();
  const cell = new Map<string, number>(); // bucket|provider → value (api/tokens)

  for (const r of rows) {
    const acc = resolveAcc(r);
    if (acc?.hidden) continue;
    const ak = akey(r.provider, r.account_key);
    if (r.source === "billing_api" && hasLocal.has(`${ak}|${r.bucket.slice(0, 10)}`)) continue;
    const input = num(r.input);
    const output = num(r.output);
    const cr = num(r.cache_read);
    const cw = num(r.cache_write);
    const reasoning = num(r.reasoning);
    // Agent token buckets are disjoint (output excludes reasoning), so the total sums all five.
    const tokens = input + output + cr + cw + reasoning;
    const cost = num(r.cost);
    const reqs = num(r.requests);
    totals.inputTokens += input;
    totals.outputTokens += output;
    totals.cacheReadTokens += cr;
    totals.cacheWriteTokens += cw;
    totals.reasoningTokens += reasoning;
    totals.tokens += tokens;
    totals.requests += reqs;

    const bump = (a: Agg) => {
      a.apiUsd += cost;
      a.tokens += tokens;
      a.requests += reqs;
    };
    bump(byProvider.get(r.provider) ?? byProvider.set(r.provider, agg()).get(r.provider)!);
    const mk = `${r.provider}\u0000${r.model}`;
    bump(
      byModel.get(mk) ??
        byModel.set(mk, { ...agg(), provider: r.provider, model: r.model }).get(mk)!,
    );
    bump(byMachine.get(r.device_id) ?? byMachine.set(r.device_id, agg()).get(r.device_id)!);
    bump(
      byAccount.get(ak) ??
        byAccount.set(ak, { ...agg(), acc, provider: r.provider, accountKey: r.account_key }).get(ak)!,
    );
    bump(byProject.get(r.project) ?? byProject.set(r.project, agg()).get(r.project)!);
    if (metric !== "real") {
      const ck = `${r.bucket}|${r.provider}`;
      cell.set(ck, (cell.get(ck) ?? 0) + (metric === "tokens" ? tokens : cost));
    }
  }

  // Real spend per provider/account from the shared spend math.
  const realByProvider = new Map<string, number>();
  const realByAccount = new Map<string, number>();
  for (const s of spendByAccount) {
    realByProvider.set(s.provider, (realByProvider.get(s.provider) ?? 0) + s.realUsd);
    realByAccount.set(akey(s.provider, s.accountKey), s.realUsd);
    if (!byProvider.has(s.provider) && s.realUsd > 0) byProvider.set(s.provider, agg());
    const ak = akey(s.provider, s.accountKey);
    if (!byAccount.has(ak) && s.realUsd > 0)
      byAccount.set(ak, {
        ...agg(),
        acc: accByKey.get(ak),
        provider: s.provider,
        accountKey: s.accountKey,
      });
  }

  // Provider ordering → series index (stable texture per provider on this page).
  const providerOrder = [...byProvider.entries()]
    .map(([p, a]) => ({ p, w: a.apiUsd + (realByProvider.get(p) ?? 0) + a.tokens / 1e9 }))
    .sort((x, y) => y.w - x.w)
    .map((x) => x.p);
  const seriesIdx = new Map(providerOrder.map((p, i) => [p, i]));

  // Real-spend chart cells (day granularity only — per-provider daily spend).
  if (metric === "real") {
    if (period.granularity === "day") {
      const perProvider = await Promise.all(
        providerOrder.map((p) =>
          getDailySpend(userId, { ...spendOpts, scope: "provider", scopeValue: p }).then((d) => ({ p, d })),
        ),
      );
      for (const { p, d } of perProvider) for (const x of d) cell.set(`${x.date}|${p}`, x.realUsd);
    } else {
      // Hourly: real spend accrues through "now", so spread it evenly over the elapsed hours.
      const elapsed = period.buckets.filter((b) => b <= period.todayKey);
      for (const p of providerOrder) {
        const v = elapsed.length ? (realByProvider.get(p) ?? 0) / elapsed.length : 0;
        for (const b of elapsed) cell.set(`${b}|${p}`, v);
      }
    }
  }

  const series: ChartSeries[] = providerOrder.map((p) => ({
    key: p,
    label: providerName(p),
    index: seriesIdx.get(p)!,
    total: 0,
  }));
  const values = period.buckets.map((b) =>
    series.map((s) => {
      const v = cell.get(`${b}|${s.key}`) ?? 0;
      s.total += v;
      return v;
    }),
  );

  const shareBase = (list: { apiUsd: number; tokens: number }[]) => {
    const api = list.reduce((s, x) => s + x.apiUsd, 0);
    if (api > 0) return (x: { apiUsd: number; tokens: number }) => x.apiUsd / api;
    const t = list.reduce((s, x) => s + x.tokens, 0);
    return (x: { apiUsd: number; tokens: number }) => (t > 0 ? x.tokens / t : 0);
  };
  const finish = (list: Omit<BreakdownRow, "share">[]): BreakdownRow[] => {
    const share = shareBase(list);
    return list
      .map((x) => ({ ...x, share: share(x) }))
      .sort((a, b) => b.apiUsd - a.apiUsd || (b.realUsd ?? 0) - (a.realUsd ?? 0) || b.tokens - a.tokens);
  };

  const deviceName = new Map(deviceRows.map((d) => [d.id, d]));
  const lastSeenAt = deviceRows.reduce<Date | null>(
    (m, d) => (d.lastSeenAt && (!m || d.lastSeenAt > m) ? d.lastSeenAt : m),
    null,
  );

  return {
    totals,
    multiplier: totals.realUsd > 0 ? totals.apiUsd / totals.realUsd : null,
    chart: {
      buckets: period.buckets,
      granularity: period.granularity,
      series,
      values,
      metric,
      currentBucket: period.todayKey,
    },
    byProvider: finish(
      [...byProvider.entries()].map(([p, a]) => ({
        key: p,
        label: providerName(p),
        apiUsd: a.apiUsd,
        realUsd: realByProvider.get(p) ?? 0,
        tokens: a.tokens,
        requests: a.requests,
        seriesIndex: seriesIdx.get(p),
      })),
    ),
    byModel: finish(
      [...byModel.values()].map((m) => ({
        key: `${m.provider}:${m.model}`,
        label: m.model || "(unknown model)",
        sub: providerName(m.provider),
        apiUsd: m.apiUsd,
        realUsd: null,
        tokens: m.tokens,
        requests: m.requests,
        seriesIndex: seriesIdx.get(m.provider),
      })),
    ),
    byMachine: finish(
      [...byMachine.entries()].map(([id, a]) => {
        const d = deviceName.get(id);
        return {
          key: id,
          label: d?.name ?? "(removed machine)",
          sub: d?.revokedAt ? "revoked" : d?.hostname && d.hostname !== d.name ? d.hostname : undefined,
          apiUsd: a.apiUsd,
          realUsd: null,
          tokens: a.tokens,
          requests: a.requests,
        };
      }),
    ),
    byAccount: finish(
      [...byAccount.entries()].map(([k, a]) => ({
        key: k,
        label: a.acc ? accountDisplay(a.acc) : a.accountKey ? `acct ${a.accountKey.slice(0, 8)}` : "default",
        sub: [providerName(a.provider), a.acc?.planName].filter(Boolean).join(" · "),
        apiUsd: a.apiUsd,
        realUsd: realByAccount.get(k) ?? 0,
        tokens: a.tokens,
        requests: a.requests,
        seriesIndex: seriesIdx.get(a.provider),
      })),
    ),
    byProject: finish(
      [...byProject.entries()].map(([p, a]) => ({
        key: p || "\u0000",
        label: p || "(no project)",
        apiUsd: a.apiUsd,
        realUsd: null,
        tokens: a.tokens,
        requests: a.requests,
      })),
    ),
    limits: limits.filter((l) => !l.hidden),
    deviceCount: deviceRows.filter((d) => !d.revokedAt).length,
    hasAnyUsage: anyUsage.length > 0,
    lastSeenAt,
  };
}
