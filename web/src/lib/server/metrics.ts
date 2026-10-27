// Shared spend math (SPEC "Cost bases"). Used by alerts, weekly summary and the dashboard.
//
//  api_equiv  = sum of agent-computed API list-price cost. Per (account, day): local_log/provider_api rows;
//               if an account-day only has billing_api rows, those are used instead (never both).
//  real       = subscription accounts: plan_monthly_usd * 12 / 365 per day (prorated by the fraction of each
//               day inside the range, from the account's first activity until now);
//               api accounts: actual billed $ (source='billing_api') for that account+day if present, else the
//               api_equiv estimate from local logs; free/unknown accounts: 0.
//  Hidden accounts are excluded unless includeHidden.
//  Device scope: subscription cost is attributed to a device by its share of that account's api_equiv in range.
import { sql, type SQL } from "drizzle-orm";
import { queryRows, num, toDate } from "./db-util";
import { daysInRange, safeTimeZone } from "./time";

export type SpendScope = "all" | "provider" | "account" | "device";
export type CostBasis = "api_equiv" | "real";

export type SpendOptions = {
  from: Date;
  to: Date;
  scope?: SpendScope;
  /** provider slug | provider_accounts.id (or account_key) | devices.id */
  scopeValue?: string | null;
  /** Used to bucket days (billing_api fallback is per local day). Default 'UTC'. */
  timezone?: string;
  includeHidden?: boolean;
  /** Override "now" (tests). Subscription proration never extends past now. */
  now?: Date;
};

export type SpendTotals = {
  apiEquivUsd: number;
  realUsd: number;
  /** real spend components */
  subscriptionUsd: number;
  apiBilledUsd: number;
  apiEstimatedUsd: number;
};

export type DailySpend = SpendTotals & { date: string };
export type AccountSpend = SpendTotals & {
  providerAccountId: string | null;
  provider: string;
  accountKey: string;
  label: string;
  billingMode: string;
  planMonthlyUsd: number | null;
};

type AccountRow = {
  id: string;
  provider: string;
  account_key: string;
  label: string;
  billing_mode: string;
  plan_monthly_usd: string | number | null;
  hidden: boolean;
  active_from: string | Date | null;
};

type UsageAgg = {
  account_id: string | null;
  provider: string;
  account_key: string;
  day: string;
  est: string | number | null;
  billed: string | number | null;
  est_n: string | number;
  billed_n: string | number;
};

const DAY_MS = 86_400_000;

function scopeFilter(scope: SpendScope, value: string | null | undefined, alias = ""): SQL {
  const col = (c: string) => sql.raw(alias ? `${alias}.${c}` : c);
  if (scope === "provider" && value) return sql` AND ${col("provider")} = ${value}`;
  if (scope === "device" && value) return sql` AND ${col("device_id")}::text = ${value}`;
  if (scope === "account" && value)
    return sql` AND (${col("provider_account_id")}::text = ${value} OR ${col("account_key")} = ${value})`;
  return sql``;
}

function emptyTotals(): SpendTotals {
  return { apiEquivUsd: 0, realUsd: 0, subscriptionUsd: 0, apiBilledUsd: 0, apiEstimatedUsd: 0 };
}

function add(a: SpendTotals, b: Partial<SpendTotals>) {
  a.apiEquivUsd += b.apiEquivUsd ?? 0;
  a.realUsd += b.realUsd ?? 0;
  a.subscriptionUsd += b.subscriptionUsd ?? 0;
  a.apiBilledUsd += b.apiBilledUsd ?? 0;
  a.apiEstimatedUsd += b.apiEstimatedUsd ?? 0;
}

function round(t: SpendTotals): SpendTotals {
  const r = (n: number) => Math.round(n * 1e6) / 1e6;
  return {
    apiEquivUsd: r(t.apiEquivUsd),
    realUsd: r(t.realUsd),
    subscriptionUsd: r(t.subscriptionUsd),
    apiBilledUsd: r(t.apiBilledUsd),
    apiEstimatedUsd: r(t.apiEstimatedUsd),
  };
}

type Computed = {
  /** key: accountKey(provider|account_key) → date → totals */
  cells: Map<string, Map<string, SpendTotals>>;
  accounts: Map<string, AccountRow | null>;
  meta: Map<string, { provider: string; accountKey: string; accountId: string | null }>;
};

const akey = (provider: string, accountKey: string) => `${provider}\u0000${accountKey}`;

async function compute(userId: string, opts: SpendOptions): Promise<Computed> {
  const tz = safeTimeZone(opts.timezone);
  const scope = opts.scope ?? "all";
  const now = opts.now ?? new Date();
  const from = opts.from;
  const to = opts.to;

  const [usage, accountRows] = await Promise.all([
    queryRows<UsageAgg>(sql`
      SELECT provider_account_id AS account_id, provider, account_key,
             to_char((hour AT TIME ZONE ${tz})::date, 'YYYY-MM-DD') AS day,
             sum(cost_usd) FILTER (WHERE source <> 'billing_api') AS est,
             sum(cost_usd) FILTER (WHERE source = 'billing_api') AS billed,
             count(*) FILTER (WHERE source <> 'billing_api') AS est_n,
             count(*) FILTER (WHERE source = 'billing_api') AS billed_n
      FROM usage_hourly
      WHERE user_id = ${userId} AND hour >= ${from.toISOString()}::timestamptz AND hour < ${to.toISOString()}::timestamptz
      ${scopeFilter(scope, opts.scopeValue)}
      GROUP BY 1, 2, 3, 4`),
    queryRows<AccountRow>(sql`
      SELECT pa.id, pa.provider, pa.account_key, pa.label, pa.billing_mode, pa.plan_monthly_usd, pa.hidden,
             LEAST(pa.created_at, fu.first_hour) AS active_from
      FROM provider_accounts pa
      LEFT JOIN LATERAL (
        SELECT min(u.hour) AS first_hour FROM usage_hourly u
        WHERE u.user_id = pa.user_id AND u.provider_account_id = pa.id
      ) fu ON pa.billing_mode = 'subscription'
      WHERE pa.user_id = ${userId}`),
  ]);

  const accountsById = new Map<string, AccountRow>();
  const accountsByKey = new Map<string, AccountRow>();
  for (const a of accountRows) {
    accountsById.set(String(a.id), a);
    accountsByKey.set(akey(a.provider, a.account_key), a);
  }

  const out: Computed = { cells: new Map(), accounts: new Map(), meta: new Map() };
  const cell = (k: string, day: string) => {
    let m = out.cells.get(k);
    if (!m) out.cells.set(k, (m = new Map()));
    let c = m.get(day);
    if (!c) m.set(day, (c = emptyTotals()));
    return c;
  };

  // Usage-derived costs, merged per account-day across devices.
  type Raw = { est: number; billed: number; estN: number; billedN: number };
  const raw = new Map<string, Map<string, Raw>>();
  for (const u of usage) {
    const acc = (u.account_id && accountsById.get(String(u.account_id))) || accountsByKey.get(akey(u.provider, u.account_key));
    if (acc?.hidden && !opts.includeHidden) continue;
    const k = akey(u.provider, u.account_key);
    out.accounts.set(k, acc ?? null);
    out.meta.set(k, { provider: u.provider, accountKey: u.account_key, accountId: acc ? String(acc.id) : null });
    let m = raw.get(k);
    if (!m) raw.set(k, (m = new Map()));
    const r = m.get(u.day) ?? { est: 0, billed: 0, estN: 0, billedN: 0 };
    r.est += num(u.est);
    r.billed += num(u.billed);
    r.estN += num(u.est_n);
    r.billedN += num(u.billed_n);
    m.set(u.day, r);
  }
  for (const [k, days] of raw) {
    const acc = out.accounts.get(k);
    const mode = acc?.billing_mode ?? "unknown";
    for (const [day, r] of days) {
      const c = cell(k, day);
      c.apiEquivUsd += r.estN > 0 ? r.est : r.billed;
      if (mode === "api") {
        if (r.billedN > 0) {
          c.apiBilledUsd += r.billed;
          c.realUsd += r.billed;
        } else {
          c.apiEstimatedUsd += r.est;
          c.realUsd += r.est;
        }
      }
    }
  }

  // Subscription proration.
  const subs = accountRows.filter(
    (a) => a.billing_mode === "subscription" && num(a.plan_monthly_usd) > 0 && (!a.hidden || opts.includeHidden),
  );
  let candidates: AccountRow[] = [];
  if (scope === "all") candidates = subs;
  else if (scope === "provider") candidates = subs.filter((a) => a.provider === opts.scopeValue);
  else if (scope === "account")
    candidates = subs.filter((a) => String(a.id) === opts.scopeValue || a.account_key === opts.scopeValue);
  else if (scope === "device") candidates = subs.filter((a) => raw.has(akey(a.provider, a.account_key)));

  let deviceShare: Map<string, number> | null = null;
  if (scope === "device" && candidates.length) {
    const totals = await queryRows<{ account_id: string; est: string | number | null }>(sql`
      SELECT provider_account_id AS account_id, sum(cost_usd) AS est FROM usage_hourly
      WHERE user_id = ${userId} AND hour >= ${from.toISOString()}::timestamptz AND hour < ${to.toISOString()}::timestamptz
        AND source <> 'billing_api' AND provider_account_id IS NOT NULL
      GROUP BY 1`);
    deviceShare = new Map();
    for (const t of totals) {
      const a = accountsById.get(String(t.account_id));
      if (!a) continue;
      const k = akey(a.provider, a.account_key);
      const mine = [...(raw.get(k)?.values() ?? [])].reduce((s, r) => s + r.est, 0);
      const all = num(t.est);
      deviceShare.set(String(a.id), all > 0 ? Math.min(1, mine / all) : 0);
    }
  }

  if (candidates.length) {
    const end = new Date(Math.min(to.getTime(), now.getTime()));
    const days = end > from ? daysInRange(from, end, tz) : [];
    for (const a of candidates) {
      const k = akey(a.provider, a.account_key);
      const share = deviceShare ? (deviceShare.get(String(a.id)) ?? 0) : 1;
      if (share <= 0) continue;
      const perDay = (num(a.plan_monthly_usd) * 12) / 365;
      const activeFrom = toDate(a.active_from) ?? from;
      out.accounts.set(k, a);
      out.meta.set(k, { provider: a.provider, accountKey: a.account_key, accountId: String(a.id) });
      for (const d of days) {
        const s = Math.max(d.start.getTime(), from.getTime(), activeFrom.getTime());
        const e = Math.min(d.end.getTime(), end.getTime());
        if (e <= s) continue;
        const dayLen = d.end.getTime() - d.start.getTime() || DAY_MS;
        const amt = perDay * ((e - s) / dayLen) * share;
        const c = cell(k, d.key);
        c.subscriptionUsd += amt;
        c.realUsd += amt;
      }
    }
  }
  return out;
}

/**
 * Token and request totals for the range with the dashboard's source rule: per (account,
 * local day) billing_api rows count only when that cell has no local_log/provider_api rows
 * (a provider can report the same usage both ways, e.g. DeepSeek falling back from billing
 * to usage data). Hidden accounts are excluded unless includeHidden.
 */
export async function getUsageCounts(userId: string, opts: SpendOptions): Promise<{ tokens: number; requests: number }> {
  const tz = safeTimeZone(opts.timezone ?? "UTC");
  const rows = await queryRows<{ tokens: string | number | null; requests: string | number | null }>(sql`
    WITH r AS (
      SELECT u.provider, u.account_key, u.source, (u.hour AT TIME ZONE ${tz})::date AS d, COALESCE(pa.hidden, false) AS hidden,
             u.input_tokens + u.output_tokens + u.cache_read_tokens + u.cache_write_tokens + u.reasoning_tokens AS tokens,
             u.requests
      FROM usage_hourly u
      LEFT JOIN provider_accounts pa ON pa.user_id = u.user_id AND pa.provider = u.provider AND pa.account_key = u.account_key
      WHERE u.user_id = ${userId}
        AND u.hour >= ${opts.from.toISOString()}::timestamptz AND u.hour < ${opts.to.toISOString()}::timestamptz
    ), has_local AS (
      SELECT DISTINCT provider, account_key, d FROM r WHERE source <> 'billing_api'
    )
    SELECT sum(r.tokens)::text AS tokens, sum(r.requests)::text AS requests
    FROM r
    WHERE (${Boolean(opts.includeHidden)} OR NOT r.hidden)
      AND NOT (r.source = 'billing_api' AND EXISTS (
        SELECT 1 FROM has_local l WHERE l.provider = r.provider AND l.account_key = r.account_key AND l.d = r.d))`);
  return { tokens: num(rows[0]?.tokens), requests: num(rows[0]?.requests) };
}

/** Totals for the range (both bases + components). */
export async function getSpendTotals(userId: string, opts: SpendOptions): Promise<SpendTotals> {
  const c = await compute(userId, opts);
  const t = emptyTotals();
  for (const days of c.cells.values()) for (const v of days.values()) add(t, v);
  return round(t);
}

/** Single number for a basis (default 'real'). */
export async function getSpend(userId: string, opts: SpendOptions & { basis?: CostBasis }): Promise<number> {
  const t = await getSpendTotals(userId, opts);
  return (opts.basis ?? "real") === "real" ? t.realUsd : t.apiEquivUsd;
}

/** Per local day (timezone) series covering every day in [from, to), zero-filled. */
export async function getDailySpend(userId: string, opts: SpendOptions): Promise<DailySpend[]> {
  const c = await compute(userId, opts);
  const byDay = new Map<string, SpendTotals>();
  for (const days of c.cells.values())
    for (const [d, v] of days) {
      const t = byDay.get(d) ?? emptyTotals();
      add(t, v);
      byDay.set(d, t);
    }
  return daysInRange(opts.from, opts.to, safeTimeZone(opts.timezone)).map((d) => ({
    date: d.key,
    ...round(byDay.get(d.key) ?? emptyTotals()),
  }));
}

function accountsFrom(c: Computed): AccountSpend[] {
  const out: AccountSpend[] = [];
  for (const [k, days] of c.cells) {
    const t = emptyTotals();
    for (const v of days.values()) add(t, v);
    const a = c.accounts.get(k) ?? null;
    const m = c.meta.get(k)!;
    out.push({
      providerAccountId: m.accountId,
      provider: m.provider,
      accountKey: m.accountKey,
      label: a?.label ?? "",
      billingMode: a?.billing_mode ?? "unknown",
      planMonthlyUsd: a?.plan_monthly_usd == null ? null : num(a.plan_monthly_usd),
      ...round(t),
    });
  }
  return out.sort((x, y) => y.realUsd - x.realUsd || y.apiEquivUsd - x.apiEquivUsd);
}

/** Per provider account totals, sorted by real spend desc. */
export async function getSpendByAccount(userId: string, opts: SpendOptions): Promise<AccountSpend[]> {
  return accountsFrom(await compute(userId, opts));
}

/**
 * getSpendByAccount plus each provider's per-day totals, from a single compute() (one pass
 * over usage + accounts). `dailyByProvider.get(p)` equals getDailySpend(scope: provider p)
 * minus its zero-filled days: scoping by provider only filters whole accounts, and an
 * account's cells don't depend on other accounts (device scope is the exception and isn't used).
 */
export async function getSpendByAccountWithDaily(
  userId: string,
  opts: SpendOptions,
): Promise<{ accounts: AccountSpend[]; dailyByProvider: Map<string, Map<string, SpendTotals>> }> {
  const c = await compute(userId, opts);
  const sums = new Map<string, Map<string, SpendTotals>>();
  for (const [k, days] of c.cells) {
    const p = c.meta.get(k)!.provider;
    let m = sums.get(p);
    if (!m) sums.set(p, (m = new Map()));
    for (const [d, v] of days) {
      const t = m.get(d) ?? emptyTotals();
      add(t, v);
      m.set(d, t);
    }
  }
  const dailyByProvider = new Map<string, Map<string, SpendTotals>>();
  for (const [p, m] of sums) dailyByProvider.set(p, new Map([...m].map(([d, t]) => [d, round(t)])));
  return { accounts: accountsFrom(c), dailyByProvider };
}

/** Per provider totals (sum of accounts). */
export async function getSpendByProvider(
  userId: string,
  opts: SpendOptions,
): Promise<(SpendTotals & { provider: string })[]> {
  const accounts = await getSpendByAccount(userId, opts);
  const m = new Map<string, SpendTotals>();
  for (const a of accounts) {
    const t = m.get(a.provider) ?? emptyTotals();
    add(t, a);
    m.set(a.provider, t);
  }
  return [...m]
    .map(([provider, t]) => ({ provider, ...round(t) }))
    .sort((x, y) => y.realUsd - x.realUsd || y.apiEquivUsd - x.apiEquivUsd);
}
