import { seriesFill } from "./patterns";
import { StackedBarsView } from "./stacked-bars-view";
import { shortDayLabel, type Granularity } from "@/lib/data/period";

export type StackedBarsProps = {
  buckets: string[];
  granularity: Granularity;
  series: { key: string; label: string; index: number; total?: number; color?: string }[];
  values: number[][]; // [bucket][series]
  format: (n: number) => string;
  currentBucket?: string;
  title: string;
  /** Render the interactive legend under the chart (hovering an entry highlights that series). */
  legend?: boolean;
  /** What the series are, for the accessible description ("provider", "model"). */
  splitBy?: string;
  /** Link for a bar that can be zoomed into (clicking it navigates there); null for none. */
  drillHref?: (bucket: string) => string | null;
};

function niceCeil(max: number): { top: number; step: number } {
  if (max <= 0) return { top: 1, step: 0.25 };
  const raw = max / 4;
  const mag = Math.pow(10, Math.floor(Math.log10(raw)));
  const norm = raw / mag;
  const step = (norm <= 1 ? 1 : norm <= 2 ? 2 : norm <= 2.5 ? 2.5 : norm <= 5 ? 5 : 10) * mag;
  return { top: step * Math.ceil(max / step), step };
}

const MONTHS = ["JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"];

/**
 * Server wrapper: scale, ticks and every label are computed and formatted here (format
 * functions can't cross into client components); StackedBarsView draws and handles hover.
 */
export function StackedBars({ buckets, granularity, series, values, format, currentBucket, title, legend, splitBy = "provider", drillHref }: StackedBarsProps) {
  const totals = values.map((row) => row.reduce((s, v) => s + v, 0));
  const max = Math.max(0, ...totals);
  const n = Math.max(1, buckets.length);
  const showTotals = n <= 16 && max > 0;
  const { top, step } = niceCeil(max * (n <= 16 ? 1.1 : 1.02));
  const ticks: { v: number; label: string }[] = [];
  for (let v = 0; v <= top + step / 2; v += step) ticks.push({ v, label: format(v) });

  // Bars from more than one year name the year: months on the axis, days in the tooltip.
  const multiYear = n > 1 && buckets[0].slice(0, 4) !== buckets[n - 1].slice(0, 4);
  const labelEvery = granularity === "hour" ? 3 : Math.max(1, Math.ceil(n / (granularity === "day" || multiYear ? 10 : 14)));
  const monthName = (b: string) => MONTHS[Number(b.slice(5, 7)) - 1];
  const xLabel = (b: string) =>
    granularity === "hour"
      ? b.slice(11, 13)
      : granularity === "day"
        ? shortDayLabel(b)
        : granularity === "month"
          ? `${monthName(b)}${multiYear ? ` ’${b.slice(2, 4)}` : ""}`
          : b;
  const heading = (b: string) => {
    if (granularity === "hour") {
      const [, m, d] = b.slice(0, 10).split("-").map(Number);
      return `${MONTHS[m - 1]} ${String(d).padStart(2, "0")} · ${b.slice(11, 13)}:00`;
    }
    if (granularity === "day") return `${shortDayLabel(b)}${multiYear ? ` ${b.slice(0, 4)}` : ""}`;
    return granularity === "month" ? `${monthName(b)} ${b.slice(0, 4)}` : b;
  };
  const peak = totals.indexOf(max);

  // X-axis labels: every `labelEvery`th bucket, plus the current bucket (drawn bold). Any regular
  // label close enough to collide with the current one is dropped. Widths are estimated in the
  // view's SVG units (960 wide, 80 of margin; 10.5px mono ≈ 6.4 units per character).
  const cur = currentBucket ? buckets.indexOf(currentBucket) : -1;
  const band = (960 - 80) / n;
  const textW = (s: string) => s.length * 6.4;
  const xLabels = buckets.map((b, i) => (i % labelEvery === 0 || i === cur ? xLabel(b) : ""));
  if (cur >= 0)
    for (let i = 0; i < n; i++)
      if (i !== cur && xLabels[i] && Math.abs(i - cur) * band < (textW(xLabels[i]) + textW(xLabels[cur])) / 2 + 6)
        xLabels[i] = "";

  return (
    <StackedBarsView
      title={title}
      ariaLabel={`${title}. Peak ${format(max)}${peak >= 0 && max > 0 ? ` ${granularity === "day" || granularity === "hour" ? "on" : "in"} ${heading(buckets[peak])}` : ""}. Hover or focus a bar for the split by ${splitBy}.`}
      buckets={buckets}
      xLabels={xLabels}
      headings={buckets.map(heading)}
      series={series.map((s, si) => ({
        key: s.key,
        label: s.label,
        index: s.index,
        color: s.color,
        total: format(s.total ?? values.reduce((a, row) => a + (row[si] ?? 0), 0)),
      }))}
      values={values}
      fmtValues={values.map((row) => row.map((v) => (v > 0 ? format(v) : "")))}
      fmtTotals={totals.map(format)}
      totals={totals}
      ticks={ticks}
      top={top}
      showTotals={showTotals}
      currentIndex={currentBucket ? buckets.indexOf(currentBucket) : -1}
      legend={Boolean(legend)}
      hrefs={drillHref ? buckets.map((b, i) => (totals[i] > 0 ? drillHref(b) : null)) : undefined}
    />
  );
}

/** Static legend, for places that render it apart from the chart. */
export function Legend({
  series,
  format,
}: {
  series: { key: string; label: string; index: number; total: number; color?: string }[];
  format: (n: number) => string;
}) {
  if (!series.length) return null;
  return (
    <ul className="flex flex-wrap gap-x-5 gap-y-2">
      {series.map((s) => (
        <li key={s.key} className="flex items-center gap-2 font-mono text-xs">
          <span aria-hidden="true" className="inline-block w-3 h-3 shrink-0" style={{ background: seriesFill(s.index, s.color) }} />
          <span className="uppercase font-bold tracking-wider">{s.label}</span>
          <span className="text-muted tabular-nums">{format(s.total)}</span>
        </li>
      ))}
    </ul>
  );
}
