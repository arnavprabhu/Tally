import { seriesFill } from "./patterns";
import { shortDayLabel } from "@/lib/data/period";

export type StackedBarsProps = {
  buckets: string[];
  granularity: "hour" | "day";
  series: { key: string; label: string; index: number }[];
  values: number[][]; // [bucket][series]
  format: (n: number) => string;
  currentBucket?: string;
  title: string;
};

function niceCeil(max: number): { top: number; step: number } {
  if (max <= 0) return { top: 1, step: 0.25 };
  const raw = max / 4;
  const mag = Math.pow(10, Math.floor(Math.log10(raw)));
  const norm = raw / mag;
  const step = (norm <= 1 ? 1 : norm <= 2 ? 2 : norm <= 2.5 ? 2.5 : norm <= 5 ? 5 : 10) * mag;
  return { top: step * Math.ceil(max / step), step };
}

const W = 960;
const H = 300;
const M = { l: 70, r: 10, t: 22, b: 36 };

export function StackedBars({
  buckets,
  granularity,
  series,
  values,
  format,
  currentBucket,
  title,
}: StackedBarsProps) {
  const totals = values.map((row) => row.reduce((s, v) => s + v, 0));
  const max = Math.max(0, ...totals);
  const { top, step } = niceCeil(max * (showTotalsHint(buckets.length) ? 1.1 : 1.02));
  const pw = W - M.l - M.r;
  const ph = H - M.t - M.b;
  const n = Math.max(1, buckets.length);
  const band = pw / n;
  const bw = Math.max(2, Math.min(band - 3, band * (n > 40 ? 0.86 : 0.7)));
  const y = (v: number) => M.t + ph - (v / top) * ph;
  const ticks: number[] = [];
  for (let v = 0; v <= top + step / 2; v += step) ticks.push(v);

  const labelEvery = granularity === "hour" ? 3 : Math.max(1, Math.ceil(n / 10));
  const xLabel = (b: string) => (granularity === "hour" ? b.slice(11, 13) : shortDayLabel(b));
  const showTotals = n <= 16 && max > 0;
  const peak = totals.indexOf(max);

  return (
    <div className="overflow-x-auto">
      <svg
        className="chart block w-full min-w-[620px] h-auto select-none"
        viewBox={`0 0 ${W} ${H}`}
        role="img"
        aria-label={`${title}. Peak ${format(max)}${peak >= 0 && max > 0 ? ` on ${xLabel(buckets[peak])}` : ""}.`}
      >
        {/* grid + y axis */}
        {ticks.map((v) => (
          <g key={v}>
            <line
              x1={M.l}
              x2={W - M.r}
              y1={y(v)}
              y2={y(v)}
              className={v === 0 ? undefined : "gridline"}
              stroke={v === 0 ? "currentColor" : undefined}
              strokeWidth={v === 0 ? 2 : 1}
              strokeDasharray={v === 0 ? undefined : "2 4"}
            />
            <text x={M.l - 10} y={y(v) + 4} textAnchor="end" fontSize="11" className="muted-text">
              {format(v)}
            </text>
          </g>
        ))}
        <line x1={M.l} x2={M.l} y1={M.t - 6} y2={M.t + ph} stroke="currentColor" strokeWidth="2" />

        {/* bars */}
        {buckets.map((b, i) => {
          const x0 = M.l + i * band;
          const bx = x0 + (band - bw) / 2;
          let acc = 0;
          const isCurrent = b === currentBucket;
          const tip =
            `${granularity === "hour" ? b.replace("T", " ") + ":00" : b} — ${format(totals[i])}` +
            series
              .map((s, si) => (values[i][si] > 0 ? `\n${s.label}: ${format(values[i][si])}` : ""))
              .join("");
          return (
            <g key={b}>
              <title>{tip}</title>
              <rect x={x0} y={M.t} width={band} height={ph} fill="transparent" className="hover:fill-[var(--grid)]" />
              {series.map((s, si) => {
                const v = values[i][si];
                if (v <= 0) return null;
                const y1 = y(acc + v);
                const y0 = y(acc);
                acc += v;
                const h = Math.max(1, y0 - y1);
                return (
                  <rect
                    key={s.key}
                    x={bx}
                    y={y0 - h}
                    width={bw}
                    height={h}
                    style={{ fill: seriesFill(s.index) }}
                    stroke="currentColor"
                    strokeWidth={bw > 6 ? 1.5 : 0.75}
                    pointerEvents="none"
                  />
                );
              })}
              {showTotals && totals[i] > 0 && (
                <text x={bx + bw / 2} y={y(totals[i]) - 6} textAnchor="middle" fontSize="10.5" fontWeight="700">
                  {format(totals[i])}
                </text>
              )}
              {(i % labelEvery === 0 || isCurrent) && (
                <text
                  x={x0 + band / 2}
                  y={H - M.b + 18}
                  textAnchor="middle"
                  fontSize="10.5"
                  fontWeight={isCurrent ? 800 : 400}
                  className={isCurrent ? undefined : "muted-text"}
                >
                  {xLabel(b)}
                </text>
              )}
              {isCurrent && (
                <path
                  d={`M${x0 + band / 2 - 5} ${H - M.b + 2} L${x0 + band / 2 + 5} ${H - M.b + 2} L${x0 + band / 2} ${H - M.b - 4} Z`}
                  fill="currentColor"
                />
              )}
            </g>
          );
        })}

        {max === 0 && (
          <g>
            <rect
              x={W / 2 - 110}
              y={M.t + ph / 2 - 18}
              width="220"
              height="36"
              style={{ fill: "var(--bg)" }}
              stroke="currentColor"
              strokeWidth="2"
            />
            <text x={W / 2} y={M.t + ph / 2 + 4} textAnchor="middle" fontSize="12" fontWeight="700">
              NO DATA IN RANGE
            </text>
          </g>
        )}
      </svg>
    </div>
  );
}

export function Legend({
  series,
  format,
}: {
  series: { key: string; label: string; index: number; total: number }[];
  format: (n: number) => string;
}) {
  if (!series.length) return null;
  return (
    <ul className="flex flex-wrap gap-x-5 gap-y-2">
      {series.map((s) => (
        <li key={s.key} className="flex items-center gap-2 font-mono text-xs">
          <svg className="chart shrink-0" width="16" height="16" aria-hidden="true">
            <rect x="1" y="1" width="14" height="14" style={{ fill: seriesFill(s.index) }} stroke="currentColor" strokeWidth="2" />
          </svg>
          <span className="uppercase font-bold tracking-wider">{s.label}</span>
          <span className="text-muted tabular-nums">{format(s.total)}</span>
        </li>
      ))}
    </ul>
  );
}

function showTotalsHint(n: number) {
  return n <= 16;
}
