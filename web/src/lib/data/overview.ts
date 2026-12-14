import { sql } from "drizzle-orm";
import { queryRows, num } from "@/lib/server/db-util";
import { getSpendByAccountWithDaily } from "@/lib/server/metrics";
import { countedUsage } from "@/lib/server/usage-rule";
import { accountDisplay, listAccounts, listDevices, type AccountRow } from "./common";
import { getLimits, type LimitItem } from "./limits";
import { BUCKET_SQL_FORMAT, type Granularity, type Period } from "./period";
import { providerName } from "./format";
import { modelFamilyColor } from "@/lib/model-colors";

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
  /** Fixed family color, when the row is a known model/provider family. */
  color?: string;
};

export type ChartSeries = { key: string; label: string; index: number; total: number; color?: string };
export type ChartData = {
  buckets: string[];
  granularity: Granularity;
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

/** One aggregate row of the overview query; `kind` names the grouping set it belongs to. */
type Row = {
  kind: "c" | "m" | "d" | "a" | "j"; // chart cell (bucket, provider) | model | device | account | project
  other: boolean; // folded long tail of a free-form dimension (model / project)
  n: string | number; // groups folded into an `other` row
  bucket: string | null;
  provider: string | null;
  account_id: string | null;
  account_key: string | null;
  device_id: string | null;
  model: string | null;
  project: string | null;
  input: string | number;
  output: string | number;
  cache_read: string | number;
  cache_write: string | number;
  reasoning: string | number;
  requests: string | number;
  cost: string | number;
};

/**
 * Max model / project groups returned before the rest are folded server-side into one
 * "other" row (totals unchanged). Both are free-form agent strings; the UI shows the top 12.
 */
export const MAX_FREEFORM_GROUPS = 100;

type Agg = { apiUsd: number; tokens: number; requests: number };
const agg = (): Agg => ({ apiUsd: 0, tokens: 0, requests: 0 });

const akey = (provider: string, accountKey: string) => `${provider}\u0000${accountKey}`;


export async function getOverview(
  userId: string,
  period: Period,
  tz: string,
  metric: Metric,
): Promise<Overview> {
  const fmt = BUCKET_SQL_FORMAT[period.granularity];
  const spendOpts = { from: period.from, to: period.to, timezone: tz };

  // One scan, one row per (bucket, provider), model, device, account and project instead of
  // their cross product. Row selection (hidden accounts, billing_api fallback per account-day)
  // happens in SQL via the shared dashboard rule; the long tail of free-form models/projects
  // is folded into one "other" row per dimension so the result stays bounded.
  const [accounts, deviceRows, rows, spend, limits, anyUsage] =
    await Promise.all([
      listAccounts(userId),
      listDevices(userId),
      queryRows<Row>(sql`
        WITH r AS (
          SELECT to_char(u.hour AT TIME ZONE ${tz}, ${sql.raw(fmt)}) AS bucket,
                 u.provider, u.provider_account_id::text AS account_id, u.account_key, u.device_id::text AS device_id,
                 u.model, u.project, u.input_tokens, u.output_tokens, u.cache_read_tokens, u.cache_write_tokens,
                 u.reasoning_tokens, u.requests, u.cost_usd
          FROM ${countedUsage(userId, { from: period.from, to: period.to, timezone: tz })} u
        ), g AS (
          SELECT CASE WHEN GROUPING(bucket) = 0 THEN 'c' WHEN GROUPING(model) = 0 THEN 'm'
                      WHEN GROUPING(device_id) = 0 THEN 'd' WHEN GROUPING(account_key) = 0 THEN 'a' ELSE 'j' END AS kind,
                 bucket, provider, min(account_id) AS account_id, account_key, device_id, model, project,
                 sum(input_tokens) AS input, sum(output_tokens) AS output,
                 sum(cache_read_tokens) AS cache_read, sum(cache_write_tokens) AS cache_write,
                 sum(reasoning_tokens) AS reasoning, sum(requests) AS requests, sum(cost_usd) AS cost
          FROM r
          GROUP BY GROUPING SETS ((bucket, provider), (provider, model), (device_id), (provider, account_key), (project))
        ), ranked AS (
          SELECT g.*, row_number() OVER (
                   PARTITION BY kind
                   ORDER BY cost DESC, input + output + cache_read + cache_write + reasoning DESC, provider, model, project
                 ) AS rn
          FROM g
        )
        SELECT kind, false AS other, 1 AS n, bucket, provider, account_id, account_key, device_id, model, project,
               input::text, output::text, cache_read::text, cache_write::text, reasoning::text, requests::text, cost::text
        FROM ranked WHERE kind NOT IN ('m', 'j') OR rn <= ${MAX_FREEFORM_GROUPS}
        UNION ALL
        SELECT kind, true, count(*), NULL, NULL, NULL, NULL, NULL, NULL, NULL,
               sum(input)::text, sum(output)::text, sum(cache_read)::text, sum(cache_write)::text,
               sum(reasoning)::text, sum(requests)::text, sum(cost)::text
        FROM ranked WHERE kind IN ('m', 'j') AND rn > ${MAX_FREEFORM_GROUPS}
        GROUP BY kind`),
      getSpendByAccountWithDaily(userId, spendOpts),
      getLimits(userId),
      queryRows<{ x: number }>(sql`SELECT 1 AS x FROM usage_hourly WHERE user_id = ${userId} LIMIT 1`),
    ]);
  const spendByAccount = spend.accounts;

  const accById = new Map<string, AccountRow>();
  const accByKey = new Map<string, AccountRow>();
  for (const a of accounts) {
    accById.set(a.id, a);
    accByKey.set(akey(a.provider, a.accountKey), a);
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
  const byModel = new Map<string, Agg & { model: string; providers: Map<string, number> }>();
  const byMachine = new Map<string, Agg>();
  const byAccount = new Map<string, Agg & { acc: AccountRow | undefined; provider: string; accountKey: string }>();
  const byProject = new Map<string, Agg>();
  const otherModels: (Agg & { n: number }) | null = rows.some((r) => r.kind === "m" && r.other) ? { ...agg(), n: 0 } : null;
  const otherProjects: (Agg & { n: number }) | null = rows.some((r) => r.kind === "j" && r.other) ? { ...agg(), n: 0 } : null;
  const cell = new Map<string, number>(); // bucket|provider → value (api/tokens)

  for (const r of rows) {
    const input = num(r.input);
    const output = num(r.output);
    const cr = num(r.cache_read);
    const cw = num(r.cache_write);
    const reasoning = num(r.reasoning);
    // Agent token buckets are disjoint (output excludes reasoning), so the total sums all five.
    const tokens = input + output + cr + cw + reasoning;
    const cost = num(r.cost);
    const reqs = num(r.requests);
    const bump = (a: Agg) => {
      a.apiUsd += cost;
      a.tokens += tokens;
      a.requests += reqs;
    };
    const provider = r.provider ?? "";

    if (r.kind === "c") {
      // (bucket, provider) cells cover every counted row exactly once: totals + per provider.
      totals.inputTokens += input;
      totals.outputTokens += output;
      totals.cacheReadTokens += cr;
      totals.cacheWriteTokens += cw;
      totals.reasoningTokens += reasoning;
      totals.tokens += tokens;
      totals.requests += reqs;
      bump(byProvider.get(provider) ?? byProvider.set(provider, agg()).get(provider)!);
      if (metric !== "real") {
        const ck = `${r.bucket}|${provider}`;
        cell.set(ck, (cell.get(ck) ?? 0) + (metric === "tokens" ? tokens : cost));
      }
    } else if (r.kind === "m") {
      if (r.other) {
        bump(otherModels!);
        otherModels!.n += num(r.n);
        continue;
      }
      const model = r.model ?? "";
      const m = byModel.get(model) ?? byModel.set(model, { ...agg(), model, providers: new Map() }).get(model)!;
      bump(m);
      // Tool share uses value, falling back to tokens for unpriced rows.
      m.providers.set(provider, (m.providers.get(provider) ?? 0) + (cost > 0 ? cost : tokens));
    } else if (r.kind === "d") {
      const id = r.device_id ?? "";
      bump(byMachine.get(id) ?? byMachine.set(id, agg()).get(id)!);
    } else if (r.kind === "a") {
      const accountKey = r.account_key ?? "";
      const ak = akey(provider, accountKey);
      const acc = (r.account_id && accById.get(String(r.account_id))) || accByKey.get(ak);
      bump(byAccount.get(ak) ?? byAccount.set(ak, { ...agg(), acc, provider, accountKey }).get(ak)!);
    } else {
      if (r.other) {
        bump(otherProjects!);
        otherProjects!.n += num(r.n);
        continue;
      }
      const project = r.project ?? "";
      bump(byProject.get(project) ?? byProject.set(project, agg()).get(project)!);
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

  // Real-spend chart cells, from per-provider daily spend (hours have no spend of their own).
  if (metric === "real") {
    if (period.granularity !== "hour") {
      // Per-provider daily spend from the same compute() as spendByAccount (no extra queries),
      // summed into the month / year a day belongs to: a bucket key is a prefix of its days.
      const keyLen = period.granularity === "day" ? 10 : period.granularity === "month" ? 7 : 4;
      for (const p of providerOrder)
        for (const [day, t] of spend.dailyByProvider.get(p) ?? []) {
          const ck = `${day.slice(0, keyLen)}|${p}`;
          cell.set(ck, (cell.get(ck) ?? 0) + t.realUsd);
        }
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
    color: modelFamilyColor(p) ?? undefined,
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
  const finish = (list: Omit<BreakdownRow, "share">[], other?: Omit<BreakdownRow, "share">): BreakdownRow[] => {
    const share = shareBase(other ? [...list, other] : list);
    const sorted = list
      .map((x) => ({ ...x, share: share(x) }))
      .sort((a, b) => b.apiUsd - a.apiUsd || (b.realUsd ?? 0) - (a.realUsd ?? 0) || b.tokens - a.tokens);
    // The folded long tail always sorts last.
    return other ? [...sorted, { ...other, share: share(other) }] : sorted;
  };
  const otherRow = (o: (Agg & { n: number }) | null, what: string): Omit<BreakdownRow, "share"> | undefined =>
    o
      ? {
          key: "\u0001other",
          label: `Other ${what}`,
          sub: `${o.n} more`,
          apiUsd: o.apiUsd,
          realUsd: null,
          tokens: o.tokens,
          requests: o.requests,
        }
      : undefined;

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
        color: modelFamilyColor(p) ?? undefined,
        sub: p === "opencode" ? "harness" : p === "opencodego" ? "provider" : undefined,
      })),
    ),
    byModel: finish(
      [...byModel.values()].map((m) => {
        const tools = [...m.providers.entries()].sort((a, b) => b[1] - a[1]);
        const sub =
          tools.length <= 1
            ? providerName(tools[0]?.[0] ?? "")
            : `${tools.slice(0, 2).map(([p]) => providerName(p)).join(", ")}${tools.length > 2 ? ` +${tools.length - 2}` : ""}`;
        return {
          key: m.model,
          label: m.model || "(unknown model)",
          sub,
          apiUsd: m.apiUsd,
          realUsd: null,
          tokens: m.tokens,
          requests: m.requests,
          seriesIndex: seriesIdx.get(tools[0]?.[0] ?? ""),
          color: modelFamilyColor(m.model) ?? undefined,
        };
      }),
      otherRow(otherModels, "models"),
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
        color: modelFamilyColor(a.provider) ?? undefined,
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
      otherRow(otherProjects, "projects"),
    ),
    limits: limits.filter((l) => !l.hidden),
    deviceCount: deviceRows.filter((d) => !d.revokedAt).length,
    hasAnyUsage: anyUsage.length > 0,
    lastSeenAt,
  };
}
