import { sql } from "drizzle-orm";
import { queryRows, num } from "@/lib/server/db-util";
import { countedUsage } from "@/lib/server/usage-rule";
import type { ChartData, ChartSeries } from "./overview";
import type { Period } from "./period";
import { providerName } from "./format";
import { modelFamilyColor } from "@/lib/model-colors";

/**
 * Models page: everything is API-equivalent value or tokens (real spend isn't attributable per model).
 * Free usage (a free or local model, or an account marked Free) is kept apart: its list-price
 * value is what it would have cost, not API value.
 */
export type ModelMetric = "api" | "tokens";
export type ModelGroup = "model" | "tool";
export type ModelSort = "api" | "free" | "tokens" | "input" | "output" | "cache" | "requests" | "rate" | "last";

export type TokenSplit = {
  input: number;
  output: number;
  cacheRead: number;
  cacheWrite: number;
  reasoning: number;
};

export type ModelRow = TokenSplit & {
  key: string;
  model: string;
  label: string;
  /** Tools (providers) the model was used through, heaviest first, with their share of the model's value. */
  tools: { provider: string; label: string; share: number }[];
  /** API-equivalent value of the usage that was not free. */
  apiUsd: number;
  /** What the free usage would have cost at list price. */
  freeUsd: number;
  /** Tokens of the free usage. */
  freeTokens: number;
  tokens: number;
  requests: number;
  share: number; // of total list-price value, paid + free (tokens if no value)
  /** List-price value (paid + free) per million tokens (all token kinds), null without tokens. */
  usdPerMtok: number | null;
  /** cache read ÷ all prompt-side tokens (input + cache read + cache write). */
  cacheHit: number | null;
  lastUsedAt: Date | null;
  /** Chart series index when the model has its own series, else undefined (folded into "Other"). */
  seriesIndex?: number;
  /** Fixed model-family color, when known. */
  color?: string;
};

export type ModelStats = {
  totals: TokenSplit & { apiUsd: number; freeUsd: number; freeTokens: number; tokens: number; requests: number };
  rows: ModelRow[];
  modelCount: number;
  chart: ChartData;
};

/** Models drawn as their own chart series; the rest stack as "Other". */
export const CHART_MODELS = 9;
const MAX_ROWS = 400;
const OTHER = "\u0001other";

type Row = {
  kind: "t" | "c"; // table row (model, provider) | chart cell (bucket, model-or-other)
  bucket: string | null;
  model: string | null;
  provider: string | null;
  input: string | number;
  output: string | number;
  cache_read: string | number;
  cache_write: string | number;
  reasoning: string | number;
  requests: string | number;
  cost: string | number;
  free_cost: string | number;
  free_tokens: string | number;
  last_hour: Date | string | null;
};

export const modelLabel = (m: string) => m || "(unknown model)";

export async function getModelStats(
  userId: string,
  period: Period,
  tz: string,
  metric: ModelMetric,
  group: ModelGroup,
): Promise<ModelStats> {
  const fmt = period.granularity === "hour" ? `'YYYY-MM-DD"T"HH24'` : `'YYYY-MM-DD'`;
  const weight = metric === "tokens" ? sql`t` : sql`cost`;

  // Same counted-row rule as the overview. The top CHART_MODELS models (by the chart metric)
  // get their own series; every other model is folded into one "other" cell per bucket in SQL.
  const rows = await queryRows<Row>(sql`
    WITH r AS (
      SELECT to_char(u.hour AT TIME ZONE ${tz}, ${sql.raw(fmt)}) AS bucket, u.hour,
             COALESCE(u.model, '') AS model, u.provider,
             u.input_tokens, u.output_tokens, u.cache_read_tokens, u.cache_write_tokens,
             u.reasoning_tokens, u.requests,
             -- cost_usd = paid value; free_cost = what the free part would have cost
             u.cost_usd - u.free_cost AS cost_usd, u.free_cost, u.free_tok,
             u.input_tokens + u.output_tokens + u.cache_read_tokens + u.cache_write_tokens + u.reasoning_tokens AS t
      FROM (
        SELECT c.*,
               CASE WHEN c.acct_billing = 'free' THEN c.cost_usd ELSE LEAST(c.free_cost_usd, c.cost_usd) END AS free_cost,
               CASE WHEN c.acct_billing = 'free'
                    THEN c.input_tokens + c.output_tokens + c.cache_read_tokens + c.cache_write_tokens + c.reasoning_tokens
                    ELSE c.free_tokens END AS free_tok
        FROM ${countedUsage(userId, { from: period.from, to: period.to, timezone: tz })} c
      ) u
    ), m AS (
      SELECT model, sum(cost_usd) AS cost, sum(t) AS t FROM r GROUP BY model
    ), top AS (
      SELECT model FROM m ORDER BY ${weight} DESC, t DESC, model LIMIT ${CHART_MODELS}
    ), tbl AS (
      SELECT 't' AS kind, NULL::text AS bucket, model, provider,
             sum(input_tokens) AS input, sum(output_tokens) AS output,
             sum(cache_read_tokens) AS cache_read, sum(cache_write_tokens) AS cache_write,
             sum(reasoning_tokens) AS reasoning, sum(requests) AS requests, sum(cost_usd) AS cost,
             sum(free_cost) AS free_cost, sum(free_tok) AS free_tokens, max(hour) AS last_hour
      FROM r GROUP BY model, provider
      ORDER BY sum(cost_usd + free_cost) DESC, sum(t) DESC
      LIMIT ${MAX_ROWS}
    ), cells AS (
      SELECT 'c' AS kind, bucket,
             CASE WHEN model IN (SELECT model FROM top) THEN model ELSE ${OTHER} END AS model,
             NULL::text AS provider, 0 AS input, 0 AS output, 0 AS cache_read, 0 AS cache_write, 0 AS reasoning,
             0 AS requests, sum(${metric === "tokens" ? sql`t` : sql`cost_usd`}) AS cost,
             0 AS free_cost, 0 AS free_tokens, NULL::timestamptz AS last_hour
      FROM r GROUP BY 2, 3
    )
    SELECT kind, bucket, model, provider, input::text, output::text, cache_read::text, cache_write::text,
           reasoning::text, requests::text, cost::text,
           free_cost::text, free_tokens::text, last_hour FROM tbl
    UNION ALL
    SELECT kind, bucket, model, provider, input::text, output::text, cache_read::text, cache_write::text,
           reasoning::text, requests::text, cost::text,
           free_cost::text, free_tokens::text, last_hour FROM cells`);

  type Acc = TokenSplit & {
    model: string;
    provider: string | null;
    apiUsd: number;
    freeUsd: number;
    freeTokens: number;
    requests: number;
    last: number;
    tools: Map<string, number>;
  };
  const byKey = new Map<string, Acc>();
  const totals = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, reasoning: 0, apiUsd: 0, freeUsd: 0, freeTokens: 0, tokens: 0, requests: 0 };
  const cell = new Map<string, number>();
  const chartTotals = new Map<string, number>();
  const modelNames = new Set<string>();

  for (const r of rows) {
    const model = r.model ?? "";
    if (r.kind === "c") {
      const v = num(r.cost);
      cell.set(`${r.bucket}|${model}`, (cell.get(`${r.bucket}|${model}`) ?? 0) + v);
      chartTotals.set(model, (chartTotals.get(model) ?? 0) + v);
      continue;
    }
    const provider = r.provider ?? "";
    modelNames.add(model);
    const key = group === "tool" ? `${model}\u0000${provider}` : model;
    const a =
      byKey.get(key) ??
      byKey
        .set(key, {
          model,
          provider: group === "tool" ? provider : null,
          input: 0,
          output: 0,
          cacheRead: 0,
          cacheWrite: 0,
          reasoning: 0,
          apiUsd: 0,
          freeUsd: 0,
          freeTokens: 0,
          requests: 0,
          last: 0,
          tools: new Map(),
        })
        .get(key)!;
    const s = {
      input: num(r.input),
      output: num(r.output),
      cacheRead: num(r.cache_read),
      cacheWrite: num(r.cache_write),
      reasoning: num(r.reasoning),
    };
    const cost = num(r.cost);
    const reqs = num(r.requests);
    const tok = s.input + s.output + s.cacheRead + s.cacheWrite + s.reasoning;
    for (const k of ["input", "output", "cacheRead", "cacheWrite", "reasoning"] as const) {
      a[k] += s[k];
      totals[k] += s[k];
    }
    const free = num(r.free_cost);
    const freeTok = num(r.free_tokens);
    a.apiUsd += cost;
    a.freeUsd += free;
    a.freeTokens += freeTok;
    a.requests += reqs;
    totals.apiUsd += cost;
    totals.freeUsd += free;
    totals.freeTokens += freeTok;
    totals.requests += reqs;
    totals.tokens += tok;
    // Tool share uses list-price value (paid + free), falling back to tokens for unpriced rows.
    a.tools.set(provider, (a.tools.get(provider) ?? 0) + (cost + free > 0 ? cost + free : tok / 1e9));
    const lh = r.last_hour ? new Date(r.last_hour).getTime() : 0;
    if (lh > a.last) a.last = lh;
  }

  // Chart series: top models by the chart metric, then "Other".
  const ordered = [...chartTotals.entries()]
    .filter(([m]) => m !== OTHER)
    .sort((x, y) => y[1] - x[1] || x[0].localeCompare(y[0]));
  const seriesIdx = new Map(ordered.map(([m], i) => [m, i]));
  const series: ChartSeries[] = ordered.map(([m]) => ({ key: m, label: modelLabel(m), index: seriesIdx.get(m)!, total: 0, color: modelFamilyColor(m) ?? undefined }));
  if (chartTotals.has(OTHER))
    series.push({ key: OTHER, label: `Other (${Math.max(0, modelNames.size - ordered.length)})`, index: CHART_MODELS, total: 0 });
  const values = period.buckets.map((b) =>
    series.map((s) => {
      const v = cell.get(`${b}|${s.key}`) ?? 0;
      s.total += v;
      return v;
    }),
  );

  const totalValue = totals.apiUsd + totals.freeUsd;
  const useValue = totalValue > 0;
  const out: ModelRow[] = [...byKey.entries()].map(([key, a]) => {
    const tokens = a.input + a.output + a.cacheRead + a.cacheWrite + a.reasoning;
    const toolTotal = [...a.tools.values()].reduce((s, v) => s + v, 0);
    const prompt = a.input + a.cacheRead + a.cacheWrite;
    return {
      key,
      model: a.model,
      label: modelLabel(a.model),
      tools: [...a.tools.entries()]
        .sort((x, y) => y[1] - x[1])
        .map(([p, v]) => ({ provider: p, label: providerName(p), share: toolTotal > 0 ? v / toolTotal : 0 })),
      input: a.input,
      output: a.output,
      cacheRead: a.cacheRead,
      cacheWrite: a.cacheWrite,
      reasoning: a.reasoning,
      apiUsd: a.apiUsd,
      freeUsd: a.freeUsd,
      freeTokens: a.freeTokens,
      tokens,
      requests: a.requests,
      share: useValue ? (a.apiUsd + a.freeUsd) / totalValue : totals.tokens > 0 ? tokens / totals.tokens : 0,
      usdPerMtok: tokens > 0 ? ((a.apiUsd + a.freeUsd) / tokens) * 1e6 : null,
      cacheHit: prompt > 0 ? a.cacheRead / prompt : null,
      lastUsedAt: a.last ? new Date(a.last) : null,
      seriesIndex: seriesIdx.get(a.model),
      color: modelFamilyColor(a.model) ?? undefined,
    };
  });

  return {
    totals,
    rows: out,
    modelCount: modelNames.size,
    chart: {
      buckets: period.buckets,
      granularity: period.granularity,
      series,
      values,
      metric,
      currentBucket: period.todayKey,
    },
  };
}

export function sortModelRows(rows: ModelRow[], sort: ModelSort): ModelRow[] {
  const key: Record<ModelSort, (r: ModelRow) => number> = {
    api: (r) => r.apiUsd,
    free: (r) => r.freeUsd || (r.freeTokens > 0 ? 1e-12 : 0),
    tokens: (r) => r.tokens,
    input: (r) => r.input,
    output: (r) => r.output + r.reasoning,
    cache: (r) => r.cacheRead + r.cacheWrite,
    requests: (r) => r.requests,
    rate: (r) => r.usdPerMtok ?? -1,
    last: (r) => r.lastUsedAt?.getTime() ?? 0,
  };
  const f = key[sort];
  return [...rows].sort((a, b) => f(b) - f(a) || b.apiUsd - a.apiUsd || b.tokens - a.tokens || a.label.localeCompare(b.label));
}
