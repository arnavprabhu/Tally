import type { Metadata } from "next";
import { pageUser } from "@/lib/data/auth";
import Link from "next/link";
import { getSettings } from "@/lib/data/common";
import { firstUsageDay, getOverview, type Metric } from "@/lib/data/overview";
import { isAllTime, periodParams, resolvePeriod } from "@/lib/data/period";
import { fmtInt, fmtMultiplier, fmtRelative, fmtTokens, fmtUsd } from "@/lib/data/format";
import { StackedBars } from "@/components/charts/stacked-bars";
import { BreakdownTable } from "@/components/dashboard/breakdown-table";
import { LimitGroupCard, groupLimits } from "@/components/dashboard/limit-card";
import { PeriodPicker } from "@/components/dashboard/period-picker";
import { ZoomBar } from "@/components/dashboard/zoom-bar";
import { ConnectFirstMachine, PageHeader, Panel } from "@/components/dashboard/ui";

export const metadata: Metadata = { title: "Overview" };

const METRICS: { key: Metric; label: string }[] = [
  { key: "api", label: "API value" },
  { key: "real", label: "Real $" },
  { key: "tokens", label: "Tokens" },
];

function Kpi({
  label,
  value,
  sub,
  primary = false,
  className = "",
}: {
  label: string;
  value: string;
  sub?: React.ReactNode;
  primary?: boolean;
  className?: string;
}) {
  return (
    <div className={`p-4 sm:p-5 min-w-0 flex flex-col justify-between gap-3 ${primary ? "inv" : "bg-bg"} ${className}`}>
      <p className={`font-mono text-[11px] font-bold uppercase tracking-[0.12em] ${primary ? "" : "text-muted"}`}>{label}</p>
      <p className="font-mono font-extrabold tabular-nums tracking-[-0.04em] leading-none text-[34px] sm:text-[44px] 2xl:text-[52px] break-all">
        {value}
      </p>
      {sub && <div className={`font-mono text-[11px] leading-snug ${primary ? "opacity-80" : "text-muted"}`}>{sub}</div>}
    </div>
  );
}

export default async function OverviewPage({ searchParams }: PageProps<"/dashboard">) {
  const user = await pageUser("/dashboard");
  const [sp, settings] = await Promise.all([searchParams, getSettings(user.id)]);
  const tz = settings.timezone;
  const now = new Date();
  const firstDay = isAllTime(sp) ? await firstUsageDay(user.id, tz) : null;
  const period = resolvePeriod(sp, tz, now, { firstDay });
  const mRaw = Array.isArray(sp.m) ? sp.m[0] : sp.m;
  const metric: Metric = mRaw === "real" || mRaw === "tokens" ? mRaw : "api";
  const ov = await getOverview(user.id, period, tz, metric);
  const limitGroups = groupLimits(ov.limits);

  if (ov.deviceCount === 0 && !ov.hasAnyUsage) {
    return (
      <>
        <PageHeader eyebrow={`Hello, ${user.name || user.email}`} title="Overview" />
        <ConnectFirstMachine />
      </>
    );
  }

  const t = ov.totals;
  const chartFmt = metric === "tokens" ? fmtTokens : (n: number) => fmtUsd(n, { compact: true });
  // Links keep every current param and change some (null = remove).
  const href = (patch: Record<string, string | null>) => {
    const s = new URLSearchParams();
    for (const [k, v] of Object.entries(sp)) if (typeof v === "string") s.set(k, v);
    for (const [k, v] of Object.entries(patch)) {
      if (v == null) s.delete(k);
      else s.set(k, v);
    }
    const qs = s.toString();
    return `/dashboard${qs ? `?${qs}` : ""}`;
  };
  const metricHref = (m: Metric) => href({ m: m === "api" ? null : m });
  const modelsQs = new URLSearchParams({ ...periodParams(period), ...(metric === "tokens" ? { m: "tokens" } : {}) }).toString();

  return (
    <>
      <PageHeader eyebrow={`${period.label} · ${tz}`} title="Overview">
        <PeriodPicker current={period.key} metric={metric} fromDay={period.fromDay} toDay={period.toDay} />
      </PageHeader>

      {/* KPI strip */}
      <div className="grid grid-cols-2 lg:grid-cols-6 2xl:grid-cols-5 gap-[2px] bg-fg border-2 border-fg shadow-hard mb-8">
        <div className="col-span-2 lg:col-span-2 2xl:col-span-1 grid">
          <Kpi
            primary
            label="Real spend"
            value={fmtUsd(t.realUsd)}
            sub={
              <>
                subs {fmtUsd(t.subscriptionUsd)} · billed {fmtUsd(t.apiBilledUsd)}
                {t.apiEstimatedUsd > 0 ? ` · est ${fmtUsd(t.apiEstimatedUsd)}` : ""}
              </>
            }
          />
        </div>
        <Kpi className="lg:col-span-2 2xl:col-span-1" label="API-equivalent value" value={fmtUsd(t.apiUsd)} sub="at public list prices" />
        <Kpi
          className="lg:col-span-2 2xl:col-span-1"
          label="Value multiplier"
          value={fmtMultiplier(ov.multiplier)}
          sub={ov.multiplier == null ? "no real spend in range" : "API value ÷ real spend"}
        />
        <Kpi
          className="lg:col-span-3 2xl:col-span-1"
          label="Tokens"
          value={fmtTokens(t.tokens)}
          sub={
            <>
              in {fmtTokens(t.inputTokens)} · out {fmtTokens(t.outputTokens)}
              {t.reasoningTokens > 0 ? ` · reason ${fmtTokens(t.reasoningTokens)}` : ""}
              <br />
              cache r {fmtTokens(t.cacheReadTokens)} · w {fmtTokens(t.cacheWriteTokens)}
            </>
          }
        />
        <Kpi
          className="lg:col-span-3 2xl:col-span-1"
          label="Requests"
          value={fmtInt(t.requests)}
          sub={`${ov.deviceCount} machine${ov.deviceCount === 1 ? "" : "s"} · last sync ${fmtRelative(ov.lastSeenAt, now.getTime())}`}
        />
      </div>

      {/* Chart */}
      <Panel
        className="mb-8"
        title={`${metric === "tokens" ? "Tokens" : metric === "real" ? "Real spend" : "API-equivalent value"} by ${period.granularity} · split by provider`}
        right={
          <nav className="seg" aria-label="Chart metric">
            {METRICS.map((m) => (
              <Link key={m.key} href={metricHref(m.key)} aria-current={metric === m.key ? "page" : undefined} scroll={false}>
                {m.label}
              </Link>
            ))}
          </nav>
        }
      >
        <ZoomBar period={period} href={href} />
        <StackedBars
          title={`${metric} by ${period.granularity}`}
          buckets={ov.chart.buckets}
          granularity={ov.chart.granularity}
          series={ov.chart.series}
          values={ov.chart.values}
          format={chartFmt}
          currentBucket={ov.chart.currentBucket}
          drillHref={period.key === "all" && period.granularity !== "hour" ? (b) => href({ p: "all", z: b, by: null }) : undefined}
          legend
        />
        {metric === "real" && period.granularity === "hour" && (
          <p className="eyebrow mt-3">Real spend spread evenly over elapsed hours</p>
        )}
      </Panel>

      {/* Limits */}
      {ov.limits.length > 0 && (
        <Panel
          className="mb-8"
          flush
          title={`Plan limits · ${limitGroups.length} account${limitGroups.length === 1 ? "" : "s"} · ${ov.limits.length} window${ov.limits.length === 1 ? "" : "s"}`}
          right={
            <Link href="/dashboard/limits" className="btn btn-sm">
              History →
            </Link>
          }
        >
          <div className="overflow-hidden">
            <div className="grid grid-cols-[minmax(0,1fr)] sm:grid-cols-[repeat(2,minmax(0,1fr))] xl:grid-cols-[repeat(3,minmax(0,1fr))] -mr-[2px] -mb-[2px] [&>*]:border-r-2 [&>*]:border-b-2 [&>*]:border-fg">
              {limitGroups.map((g) => (
                <LimitGroupCard key={g.key} g={g} />
              ))}
            </div>
          </div>
        </Panel>
      )}

      {/* Breakdowns */}
      <div className="grid 2xl:grid-cols-2 gap-8">
        <Panel title="By provider" flush>
          <BreakdownTable rows={ov.byProvider} nameHeader="Provider" showReal />
        </Panel>
        <Panel title="By account" flush right={<Link href="/dashboard/accounts" className="btn btn-sm">Edit</Link>}>
          <BreakdownTable rows={ov.byAccount} nameHeader="Account" showReal />
        </Panel>
        <Panel title="By model" flush right={<Link href={`/dashboard/models${modelsQs ? `?${modelsQs}` : ""}`} className="btn btn-sm">Details →</Link>}>
          <BreakdownTable rows={ov.byModel} nameHeader="Model" max={12} />
        </Panel>
        <Panel title="By project" flush>
          <BreakdownTable rows={ov.byProject} nameHeader="Project" max={12} />
        </Panel>
        <Panel title="By machine" flush className="2xl:col-span-2" right={<Link href="/dashboard/machines" className="btn btn-sm">Manage</Link>}>
          <BreakdownTable rows={ov.byMachine} nameHeader="Machine" />
        </Panel>
      </div>
    </>
  );
}
