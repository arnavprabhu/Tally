import type { Metadata } from "next";
import Link from "next/link";
import { pageUser } from "@/lib/data/auth";
import { getSettings } from "@/lib/data/common";
import { firstUsageDay } from "@/lib/data/overview";
import { isAllTime, resolvePeriod } from "@/lib/data/period";
import { fmtInt, fmtPct, fmtRelative, fmtTokens, fmtUsd } from "@/lib/data/format";
import {
  getModelStats,
  sortModelRows,
  type ModelGroup,
  type ModelMetric,
  type ModelRow,
  type ModelSort,
  type TokenSplit,
} from "@/lib/data/models";
import { StackedBars } from "@/components/charts/stacked-bars";
import { ShareBar } from "@/components/charts/meter";
import { seriesFill, Swatch } from "@/components/charts/patterns";
import { PeriodPicker } from "@/components/dashboard/period-picker";
import { ZoomBar } from "@/components/dashboard/zoom-bar";
import { EmptyState, PageHeader, Panel } from "@/components/dashboard/ui";

export const metadata: Metadata = { title: "Models" };

const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v);

const SORTS: ModelSort[] = ["api", "free", "tokens", "input", "output", "cache", "requests", "rate", "last"];

/** Token kinds, in the order the breakdown tiles show them. */
const KINDS: { key: keyof TokenSplit; label: string; hint: string }[] = [
  { key: "input", label: "Input", hint: "fresh prompt tokens" },
  { key: "cacheRead", label: "Cache read", hint: "prompt reused from cache" },
  { key: "cacheWrite", label: "Cache write", hint: "prompt written to cache" },
  { key: "output", label: "Output", hint: "generated text" },
  { key: "reasoning", label: "Reasoning", hint: "thinking tokens" },
];

/** One tile per token kind: count, share of all tokens and a share meter. */
function TokenBreakdown({ s, total }: { s: TokenSplit; total: number }) {
  return (
    <div className="grid grid-cols-2 sm:grid-cols-3 xl:grid-cols-5 gap-[2px] bg-fg">
      {KINDS.map((k) => {
        const share = total > 0 ? s[k.key] / total : 0;
        const pct = share * 100;
        return (
          <div key={k.key} className="bg-bg p-4 min-w-0 flex flex-col gap-2">
            <p className="font-mono text-[11px] font-bold uppercase tracking-[0.12em] text-muted">{k.label}</p>
            <p className="font-mono font-extrabold tabular-nums tracking-[-0.03em] leading-none text-[26px]">
              {fmtTokens(s[k.key])}
            </p>
            <div
              className="h-2 border-[1.5px] border-fg"
              role="meter"
              aria-label={`${k.label} share of tokens`}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={Math.round(pct)}
            >
              <div className="h-full bg-fg" style={{ width: share > 0 ? `max(2px, ${pct}%)` : 0 }} />
            </div>
            <p className="font-mono text-[11px] text-muted leading-snug">
              <span className="text-fg font-bold tabular-nums">{fmtPct(pct, pct > 0 && pct < 10 ? 1 : 0)}</span> · {k.hint}
            </p>
          </div>
        );
      })}
    </div>
  );
}

function Stat({
  label,
  value,
  sub,
  primary = false,
  text = false,
}: {
  label: string;
  value: string;
  sub?: React.ReactNode;
  primary?: boolean;
  /** Value is a name (model id), not a number: smaller type that wraps instead of truncating. */
  text?: boolean;
}) {
  return (
    <div className={`p-4 sm:p-5 min-w-0 flex flex-col justify-between gap-3 ${primary ? "inv" : "bg-bg"}`}>
      <p className={`font-mono text-[11px] font-bold uppercase tracking-[0.12em] ${primary ? "" : "text-muted"}`}>{label}</p>
      <p
        className={`font-mono font-extrabold tracking-[-0.03em] ${
          text
            ? "text-[20px] sm:text-[24px] leading-[1.15] [overflow-wrap:anywhere] line-clamp-2"
            : "tabular-nums leading-none text-[30px] sm:text-[38px] truncate"
        }`}
        title={value}
      >
        {value}
      </p>
      {sub && <div className={`font-mono text-[11px] leading-snug [overflow-wrap:anywhere] ${primary ? "opacity-80" : "text-muted"}`}>{sub}</div>}
    </div>
  );
}

const rate = (r: { usdPerMtok: number | null }) => (r.usdPerMtok == null ? "—" : `${fmtUsd(r.usdPerMtok)}/M`);

/** "Would've paid" cell: list-price value of the free usage; "—" when none was free. */
const wouldHavePaid = (r: { freeUsd: number; freeTokens: number }) =>
  r.freeTokens <= 0 && r.freeUsd <= 0 ? "—" : r.freeUsd > 0 ? fmtUsd(r.freeUsd) : "no price";

export default async function ModelsPage({ searchParams }: PageProps<"/dashboard/models">) {
  const user = await pageUser("/dashboard/models");
  const [sp, settings] = await Promise.all([searchParams, getSettings(user.id)]);
  const tz = settings.timezone;
  const now = new Date();
  const firstDay = isAllTime(sp) ? await firstUsageDay(user.id, tz) : null;
  const period = resolvePeriod(sp, tz, now, { firstDay });
  const metric: ModelMetric = one(sp.m) === "tokens" ? "tokens" : "api";
  const group: ModelGroup = one(sp.g) === "tool" ? "tool" : "model";
  const sRaw = one(sp.sort) as ModelSort | undefined;
  const sort: ModelSort = sRaw && SORTS.includes(sRaw) ? sRaw : metric === "tokens" ? "tokens" : "api";

  const st = await getModelStats(user.id, period, tz, metric, group);
  const rows = sortModelRows(st.rows, sort);
  const t = st.totals;
  const nowMs = now.getTime();

  // Links keep every current param and change one.
  const href = (patch: Record<string, string | null>) => {
    const s = new URLSearchParams();
    for (const [k, v] of Object.entries(sp)) if (typeof v === "string") s.set(k, v);
    for (const [k, v] of Object.entries(patch)) {
      if (v == null) s.delete(k);
      else s.set(k, v);
    }
    const qs = s.toString();
    return `/dashboard/models${qs ? `?${qs}` : ""}`;
  };
  const keep: Record<string, string> = {};
  if (group !== "model") keep.g = group;
  if (one(sp.sort)) keep.sort = sort;

  const byValue = [...st.rows].sort((a, b) => b.apiUsd - a.apiUsd);
  const byTokens = [...st.rows].sort((a, b) => b.tokens - a.tokens);
  const topValue = byValue[0];
  const topTokens = byTokens[0];
  const priced = st.rows.filter((r) => r.usdPerMtok != null && r.apiUsd + r.freeUsd > 0);
  const priciest = [...priced].sort((a, b) => b.usdPerMtok! - a.usdPerMtok!)[0];
  const cacheHit = t.input + t.cacheRead + t.cacheWrite > 0 ? t.cacheRead / (t.input + t.cacheRead + t.cacheWrite) : null;
  const unpriced = st.rows.filter((r) => r.apiUsd + r.freeUsd <= 0 && r.tokens > 0);
  const listValue = t.apiUsd + t.freeUsd;

  const th = (k: ModelSort, label: string) => <SortTh key={k} k={k} label={label} active={sort === k} href={href({ sort: k })} />;

  return (
    <>
      <PageHeader eyebrow={`${period.label} · ${tz}`} title="Models">
        <PeriodPicker
          current={period.key}
          metric={metric}
          fromDay={period.fromDay}
          toDay={period.toDay}
          basePath="/dashboard/models"
          keep={keep}
        />
      </PageHeader>

      {st.rows.length === 0 ? (
        <Panel title="Models">
          <EmptyState title="No model usage in range">Try a longer period, or check that your machines are syncing.</EmptyState>
        </Panel>
      ) : (
        <>
          {/* Headline stats */}
          <div className="grid grid-cols-2 lg:grid-cols-5 gap-[2px] bg-fg border-2 border-fg shadow-hard mb-8">
            <Stat
              primary
              label="Models used"
              value={fmtInt(st.modelCount)}
              sub={`${fmtUsd(t.apiUsd)} API value · ${fmtTokens(t.tokens)} tokens`}
            />
            <Stat
              label="Top by value"
              text
              value={topValue ? topValue.label : "—"}
              sub={topValue ? `${fmtUsd(topValue.apiUsd)} · ${fmtPct(t.apiUsd ? (topValue.apiUsd / t.apiUsd) * 100 : 0)} of API value` : undefined}
            />
            <Stat
              label="Top by tokens"
              text
              value={topTokens ? topTokens.label : "—"}
              sub={topTokens ? `${fmtTokens(topTokens.tokens)} · ${fmtPct(t.tokens ? (topTokens.tokens / t.tokens) * 100 : 0)} of tokens` : undefined}
            />
            <Stat
              label="Blended rate"
              value={t.tokens > 0 ? `${fmtUsd((listValue / t.tokens) * 1e6)}/M` : "—"}
              sub={
                <>
                  cache hit {cacheHit == null ? "—" : fmtPct(cacheHit * 100)}
                  {priciest ? ` · priciest ${priciest.label} ${rate(priciest)}` : ""}
                </>
              }
            />
            <div className="col-span-2 lg:col-span-1 grid">
              <Stat
                label="Free · would've paid"
                value={t.freeTokens > 0 ? fmtUsd(t.freeUsd) : "—"}
                sub={
                  t.freeTokens > 0
                    ? `${fmtTokens(t.freeTokens)} free tokens at list price · not in API value`
                    : "no free or local model usage"
                }
              />
            </div>
          </div>

          {/* Chart */}
          <Panel
            className="mb-8"
            title={`${metric === "tokens" ? "Tokens" : "API-equivalent value"} by ${period.granularity} · split by model`}
            right={
              <nav className="seg" aria-label="Chart metric">
                <Link href={href({ m: null, sort: null })} aria-current={metric === "api" ? "page" : undefined} scroll={false}>
                  API value
                </Link>
                <Link href={href({ m: "tokens", sort: null })} aria-current={metric === "tokens" ? "page" : undefined} scroll={false}>
                  Tokens
                </Link>
              </nav>
            }
          >
            <ZoomBar period={period} href={href} />
            <StackedBars
              title={`${metric} by ${period.granularity} by model`}
              buckets={st.chart.buckets}
              granularity={st.chart.granularity}
              series={st.chart.series}
              values={st.chart.values}
              format={metric === "tokens" ? fmtTokens : (n: number) => fmtUsd(n, { compact: true })}
              currentBucket={st.chart.currentBucket}
              drillHref={period.key === "all" && period.granularity !== "hour" ? (b) => href({ p: "all", z: b, by: null }) : undefined}
              splitBy="model"
              legend
            />
          </Panel>

          {/* Token breakdown */}
          <Panel className="mb-8" flush title={`Tokens by kind · ${fmtTokens(t.tokens)} total · ${fmtInt(t.requests)} requests`}>
            <TokenBreakdown s={t} total={t.tokens} />
          </Panel>

          {/* Full table */}
          <Panel
            flush
            title={`${rows.length} ${group === "tool" ? "model × tool rows" : "models"}`}
            right={
              <nav className="seg" aria-label="Grouping">
                <Link href={href({ g: null })} aria-current={group === "model" ? "page" : undefined} scroll={false}>
                  By model
                </Link>
                <Link href={href({ g: "tool" })} aria-current={group === "tool" ? "page" : undefined} scroll={false}>
                  Model × tool
                </Link>
              </nav>
            }
          >
            <div className="overflow-x-auto">
              <table className="tbl">
                <thead>
                  <tr>
                    <th scope="col">Model</th>
                    {th("api", "API value")}
                    {th("free", "Would've paid")}
                    <th scope="col" className="w-[140px]">Share</th>
                    {th("tokens", "Tokens")}
                    {th("input", "Input")}
                    {th("output", "Output")}
                    {th("cache", "Cache r / w")}
                    <th scope="col" className="r">Hit</th>
                    {th("requests", "Reqs")}
                    {th("rate", "$/M tok")}
                    {th("last", "Last used")}
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r) => (
                    <ModelTr key={r.key} r={r} group={group} nowMs={nowMs} />
                  ))}
                </tbody>
                <tfoot>
                  <tr className="font-bold">
                    <td className="border-t-2 border-fg">Total</td>
                    <td className="r border-t-2 border-fg">{fmtUsd(t.apiUsd)}</td>
                    <td className="r border-t-2 border-fg">{t.freeTokens > 0 ? fmtUsd(t.freeUsd) : "—"}</td>
                    <td className="border-t-2 border-fg" />
                    <td className="r border-t-2 border-fg">{fmtTokens(t.tokens)}</td>
                    <td className="r border-t-2 border-fg">{fmtTokens(t.input)}</td>
                    <td className="r border-t-2 border-fg">{fmtTokens(t.output + t.reasoning)}</td>
                    <td className="r border-t-2 border-fg">
                      {fmtTokens(t.cacheRead)} / {fmtTokens(t.cacheWrite)}
                    </td>
                    <td className="r border-t-2 border-fg">{cacheHit == null ? "—" : fmtPct(cacheHit * 100)}</td>
                    <td className="r border-t-2 border-fg">{fmtInt(t.requests)}</td>
                    <td className="r border-t-2 border-fg">{t.tokens > 0 ? `${fmtUsd((listValue / t.tokens) * 1e6)}/M` : "—"}</td>
                    <td className="border-t-2 border-fg" />
                  </tr>
                </tfoot>
              </table>
            </div>
            <p className="eyebrow px-4 py-3 border-t-2 border-fg">
              API value counts paid and subscription usage at list price. Free usage (free models, local models and
              accounts marked Free) shows under Would&apos;ve paid instead: what it would have cost at the same list price.
            </p>
            {unpriced.length > 0 && (
              <p className="eyebrow px-4 py-3 border-t-2 border-fg">
                {unpriced.length} model{unpriced.length === 1 ? " has" : "s have"} no list price yet, so {unpriced.length === 1 ? "it shows" : "they show"} $0
              </p>
            )}
          </Panel>
        </>
      )}
    </>
  );
}

function SortTh({ k, label, active, href }: { k: ModelSort; label: string; active: boolean; href: string }) {
  return (
    <th scope="col" className="r" aria-sort={active ? "descending" : undefined} data-sort={k}>
      <Link href={href} scroll={false} className={`hover:underline ${active ? "text-fg" : ""}`}>
        {label}
        {active ? " ↓" : ""}
      </Link>
    </th>
  );
}

function ModelTr({ r, group, nowMs }: { r: ModelRow; group: ModelGroup; nowMs: number }) {
  const sub =
    group === "tool"
      ? r.tools[0]?.label
      : r.tools.length === 1
        ? r.tools[0].label
        : r.tools.map((x) => `${x.label} ${Math.round(x.share * 100)}%`).join(" · ");
  return (
    <tr>
      <td className="max-w-[280px]">
        <div className="flex items-center gap-2 min-w-0">
          {r.seriesIndex != null || r.color ? (
            <Swatch index={r.seriesIndex ?? 0} size={12} color={r.color} />
          ) : (
            <span aria-hidden="true" className="inline-block w-3 h-3 shrink-0 border-[1.5px] border-fg" />
          )}
          <div className="min-w-0">
            <div className="flex items-center gap-1.5 min-w-0">
              <span className="truncate font-bold" title={r.label}>
                {r.label}
              </span>
              {r.freeTokens > 0 && (
                <span
                  className="shrink-0 border-[1.5px] border-fg px-1 text-[10px] font-bold uppercase tracking-wider leading-tight"
                  title={`${fmtTokens(r.freeTokens)} of ${fmtTokens(r.tokens)} tokens were free`}
                >
                  {r.freeTokens >= r.tokens ? "free" : `${Math.max(1, Math.round((r.freeTokens / r.tokens) * 100))}% free`}
                </span>
              )}
            </div>
            {sub && (
              <div className="truncate text-[11px] text-muted uppercase tracking-wider" title={sub}>
                {sub}
              </div>
            )}
          </div>
        </div>
      </td>
      <td className="r font-bold">{fmtUsd(r.apiUsd)}</td>
      <td className="r">{wouldHavePaid(r)}</td>
      <td>
        <ShareBar share={r.share} fill={r.color ?? (r.seriesIndex != null ? seriesFill(r.seriesIndex) : "url(#tp-dots)")} />
      </td>
      <td className="r">{fmtTokens(r.tokens)}</td>
      <td className="r">{fmtTokens(r.input)}</td>
      <td className="r" title={r.reasoning > 0 ? `output ${fmtInt(r.output)} + reasoning ${fmtInt(r.reasoning)}` : undefined}>
        {fmtTokens(r.output + r.reasoning)}
      </td>
      <td className="r whitespace-nowrap">
        {fmtTokens(r.cacheRead)} / {fmtTokens(r.cacheWrite)}
      </td>
      <td className="r">{r.cacheHit == null ? "—" : fmtPct(r.cacheHit * 100)}</td>
      <td className="r">{fmtInt(r.requests)}</td>
      <td className="r whitespace-nowrap">{rate(r)}</td>
      <td className="r whitespace-nowrap text-muted">{fmtRelative(r.lastUsedAt, nowMs)}</td>
    </tr>
  );
}
