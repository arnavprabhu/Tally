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
import { EmptyState, PageHeader, Panel } from "@/components/dashboard/ui";

export const metadata: Metadata = { title: "Models" };

const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v);

const SORTS: ModelSort[] = ["api", "tokens", "input", "output", "cache", "requests", "rate", "last"];

/** Token kinds, drawn in this order in every mix bar. */
const MIX: { key: keyof TokenSplit; label: string; fill: string }[] = [
  { key: "input", label: "Input", fill: "var(--fg)" },
  { key: "cacheRead", label: "Cache read", fill: "url(#tp-dots)" },
  { key: "cacheWrite", label: "Cache write", fill: "url(#tp-diag)" },
  { key: "output", label: "Output", fill: "var(--accent)" },
  { key: "reasoning", label: "Reasoning", fill: "var(--s3)" },
];

function MixBar({ s, total, className = "h-3" }: { s: TokenSplit; total: number; className?: string }) {
  let x = 0;
  const label = MIX.filter((m) => s[m.key] > 0)
    .map((m) => `${m.label} ${total > 0 ? Math.round((s[m.key] / total) * 100) : 0}%`)
    .join(", ");
  return (
    <svg
      className={`chart block w-full border-[1.5px] border-fg ${className}`}
      preserveAspectRatio="none"
      viewBox="0 0 100 10"
      role="img"
      aria-label={`Token mix: ${label || "none"}`}
    >
      {total > 0 &&
        MIX.map((m) => {
          const w = (s[m.key] / total) * 100;
          if (w <= 0) return null;
          const r = <rect key={m.key} x={x} y="0" width={w} height="10" style={{ fill: m.fill }} />;
          x += w;
          return r;
        })}
    </svg>
  );
}

function MixLegend({ s, total }: { s?: TokenSplit; total?: number }) {
  return (
    <ul className="flex flex-wrap gap-x-4 gap-y-1.5 font-mono text-[11px]">
      {MIX.map((m) => (
        <li key={m.key} className="flex items-center gap-1.5">
          <svg className="chart w-3 h-3 border-[1.5px] border-fg shrink-0" viewBox="0 0 10 10" aria-hidden="true">
            <rect width="10" height="10" style={{ fill: m.fill }} />
          </svg>
          <span className="uppercase font-bold tracking-wider">{m.label}</span>
          {s && (
            <span className="text-muted tabular-nums">
              {fmtTokens(s[m.key])}
              {total ? ` · ${fmtPct((s[m.key] / total) * 100, s[m.key] / total < 0.1 ? 1 : 0)}` : ""}
            </span>
          )}
        </li>
      ))}
    </ul>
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
  const priced = st.rows.filter((r) => r.usdPerMtok != null && r.apiUsd > 0);
  const priciest = [...priced].sort((a, b) => b.usdPerMtok! - a.usdPerMtok!)[0];
  const cacheHit = t.input + t.cacheRead + t.cacheWrite > 0 ? t.cacheRead / (t.input + t.cacheRead + t.cacheWrite) : null;
  const unpriced = st.rows.filter((r) => r.apiUsd <= 0 && r.tokens > 0);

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
          <div className="grid grid-cols-2 lg:grid-cols-4 gap-[2px] bg-fg border-2 border-fg shadow-hard mb-8">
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
              sub={topValue ? `${fmtUsd(topValue.apiUsd)} · ${fmtPct(topValue.share * 100)} of value` : undefined}
            />
            <Stat
              label="Top by tokens"
              text
              value={topTokens ? topTokens.label : "—"}
              sub={topTokens ? `${fmtTokens(topTokens.tokens)} · ${fmtPct(t.tokens ? (topTokens.tokens / t.tokens) * 100 : 0)} of tokens` : undefined}
            />
            <Stat
              label="Blended rate"
              value={t.tokens > 0 ? `${fmtUsd((t.apiUsd / t.tokens) * 1e6)}/M` : "—"}
              sub={
                <>
                  cache hit {cacheHit == null ? "—" : fmtPct(cacheHit * 100)}
                  {priciest ? ` · priciest ${priciest.label} ${rate(priciest)}` : ""}
                </>
              }
            />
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
            <StackedBars
              title={`${metric} by ${period.granularity} by model`}
              buckets={st.chart.buckets}
              granularity={st.chart.granularity}
              series={st.chart.series}
              values={st.chart.values}
              format={metric === "tokens" ? fmtTokens : (n: number) => fmtUsd(n, { compact: true })}
              currentBucket={st.chart.currentBucket}
              splitBy="model"
              legend
            />
          </Panel>

          {/* Overall token mix */}
          <Panel className="mb-8" title={`Token mix · ${fmtTokens(t.tokens)} tokens · ${fmtInt(t.requests)} requests`}>
            <MixBar s={t} total={t.tokens} className="h-6 border-2" />
            <div className="mt-3">
              <MixLegend s={t} total={t.tokens} />
            </div>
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
            <div className="px-4 py-3 border-b-2 border-fg">
              <MixLegend />
            </div>
            <div className="overflow-x-auto">
              <table className="tbl">
                <thead>
                  <tr>
                    <th scope="col">Model</th>
                    {th("api", "API value")}
                    <th scope="col" className="w-[140px]">Share</th>
                    {th("tokens", "Tokens")}
                    <th scope="col" className="min-w-[140px]">Mix</th>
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
                    <td className="border-t-2 border-fg" />
                    <td className="r border-t-2 border-fg">{fmtTokens(t.tokens)}</td>
                    <td className="border-t-2 border-fg">
                      <MixBar s={t} total={t.tokens} />
                    </td>
                    <td className="r border-t-2 border-fg">{fmtTokens(t.input)}</td>
                    <td className="r border-t-2 border-fg">{fmtTokens(t.output + t.reasoning)}</td>
                    <td className="r border-t-2 border-fg">
                      {fmtTokens(t.cacheRead)} / {fmtTokens(t.cacheWrite)}
                    </td>
                    <td className="r border-t-2 border-fg">{cacheHit == null ? "—" : fmtPct(cacheHit * 100)}</td>
                    <td className="r border-t-2 border-fg">{fmtInt(t.requests)}</td>
                    <td className="r border-t-2 border-fg">{t.tokens > 0 ? `${fmtUsd((t.apiUsd / t.tokens) * 1e6)}/M` : "—"}</td>
                    <td className="border-t-2 border-fg" />
                  </tr>
                </tfoot>
              </table>
            </div>
            {unpriced.length > 0 && (
              <p className="eyebrow px-4 py-3 border-t-2 border-fg">
                {unpriced.length} model{unpriced.length === 1 ? " has" : "s have"} no list price yet, so {unpriced.length === 1 ? "it shows" : "they show"} $0 API value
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
          {r.seriesIndex != null ? (
            <Swatch index={r.seriesIndex} size={12} />
          ) : (
            <span aria-hidden="true" className="inline-block w-3 h-3 shrink-0 border-[1.5px] border-fg" />
          )}
          <div className="min-w-0">
            <div className="truncate font-bold" title={r.label}>
              {r.label}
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
      <td>
        <ShareBar share={r.share} fill={r.seriesIndex != null ? seriesFill(r.seriesIndex) : "url(#tp-dots)"} />
      </td>
      <td className="r">{fmtTokens(r.tokens)}</td>
      <td>
        <MixBar s={r} total={r.tokens} />
      </td>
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
