"use client";

import { useId, useLayoutEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { seriesFill } from "./patterns";

// Interactive stacked bars. All numbers arrive pre-formatted from the server wrapper
// (stacked-bars.tsx) because format functions can't cross the server/client boundary.

export type ChartSeriesView = {
  key: string;
  label: string;
  index: number;
  color?: string;
  total: string;
};

export type StackedBarsViewProps = {
  title: string;
  ariaLabel: string;
  buckets: string[];
  /** Short x-axis label per bucket ("" = not labelled) and full tooltip heading. */
  xLabels: string[];
  headings: string[];
  series: ChartSeriesView[];
  values: number[][]; // [bucket][series]
  fmtValues: string[][]; // [bucket][series]
  fmtTotals: string[];
  totals: number[];
  ticks: { v: number; label: string }[];
  top: number;
  showTotals: boolean;
  currentIndex: number;
  legend: boolean;
  /** Per bucket: where clicking the bar zooms to (null = not zoomable). */
  hrefs?: (string | null)[];
};

const W = 960;
const H = 300;
const M = { l: 70, r: 10, t: 22, b: 36 };

export function StackedBarsView(p: StackedBarsViewProps) {
  const [hover, setHover] = useState<{ i: number; s: number | null } | null>(null);
  const [legendHover, setLegendHover] = useState<number | null>(null);
  // Zooming: a click (or Enter) on a bar opens its link. A touch has no hover, so the first tap
  // on a bar only shows its tooltip and the second one zooms.
  const router = useRouter();
  const [touch, setTouch] = useState(false);
  const armed = useRef(-1); // bar the last tap landed on
  const firstTap = useRef(false);
  const zoom = (i: number) => {
    const href = p.hrefs?.[i];
    if (href) router.push(href, { scroll: false });
  };
  const tipId = useId();
  const scrollRef = useRef<HTMLDivElement>(null);
  const tipRef = useRef<HTMLDivElement>(null);
  const pw = W - M.l - M.r;
  const ph = H - M.t - M.b;
  const n = Math.max(1, p.buckets.length);
  const band = pw / n;
  const bw = Math.max(2, Math.min(band - 3, band * (n > 40 ? 0.86 : 0.7)));
  const y = (v: number) => M.t + ph - (v / p.top) * ph;
  const gap = bw > 6 ? 1.5 : 0.75; // background-colored seam between stacked segments
  const focusSeries = hover?.s ?? legendHover;
  const empty = p.totals.every((t) => t <= 0);

  const tip = hover && p.totals[hover.i] > 0 ? hover : null;
  const tipI = tip?.i ?? -1;

  // Place the tooltip against the *visible* part of the chart: on narrow screens the chart
  // scrolls horizontally, so a position relative to the full chart width can land off-screen.
  // Prefer the right of the bar, flip left when it doesn't fit, and clamp inside the view.
  const placeTip = () => {
    const sc = scrollRef.current;
    const el = tipRef.current;
    if (tipI < 0 || !sc || !el) return;
    const view = sc.clientWidth;
    const x = ((M.l + (tipI + 0.5) * band) / W) * sc.scrollWidth - sc.scrollLeft;
    const w = el.offsetWidth;
    const pad = 4;
    let left = x + 14;
    if (left + w > view - pad) left = x - 14 - w;
    left = Math.max(pad, Math.min(left, view - w - pad));
    el.style.left = `${left}px`;
    el.style.visibility = "visible";
  };
  useLayoutEffect(placeTip, [tipI, band, hover]);

  return (
    <div>
      <div className="relative">
        <div ref={scrollRef} className="overflow-x-auto" onScroll={placeTip}>
          <div className="relative min-w-[620px]" onPointerLeave={() => setHover(null)}>
            <svg
              className="chart block w-full h-auto select-none"
              viewBox={`0 0 ${W} ${H}`}
              role="img"
              aria-label={p.ariaLabel}
              aria-describedby={tip ? tipId : undefined}
            >
              {p.ticks.map((t) => (
                <g key={t.v}>
                  <line
                    x1={M.l}
                    x2={W - M.r}
                    y1={y(t.v)}
                    y2={y(t.v)}
                    className={t.v === 0 ? undefined : "gridline"}
                    stroke={t.v === 0 ? "currentColor" : undefined}
                    strokeWidth={t.v === 0 ? 2 : 1}
                    strokeDasharray={t.v === 0 ? undefined : "2 4"}
                  />
                  <text x={M.l - 10} y={y(t.v) + 4} textAnchor="end" fontSize="11" className="muted-text">
                    {t.label}
                  </text>
                </g>
              ))}
              <line x1={M.l} x2={M.l} y1={M.t - 6} y2={M.t + ph} stroke="currentColor" strokeWidth="2" />

              {p.buckets.map((b, i) => {
                const x0 = M.l + i * band;
                const bx = x0 + (band - bw) / 2;
                const isCurrent = i === p.currentIndex;
                const dimBar = hover != null && hover.i !== i;
                const href = p.hrefs?.[i] ?? null;
                let acc = 0;
                return (
                  <g
                    key={b}
                    tabIndex={p.totals[i] > 0 ? 0 : -1}
                    onFocus={() => setHover({ i, s: null })}
                    onBlur={() => {
                      setHover(null);
                      if (armed.current === i) armed.current = -1;
                    }}
                    onPointerEnter={() => setHover({ i, s: null })}
                    onPointerDown={(e) => {
                      const isTouch = e.pointerType === "touch";
                      setTouch(isTouch);
                      firstTap.current = isTouch && armed.current !== i;
                      armed.current = i;
                    }}
                    onClick={() => {
                      if (firstTap.current) firstTap.current = false;
                      else zoom(i);
                    }}
                    onKeyDown={(e) => {
                      if (href && (e.key === "Enter" || e.key === " ")) {
                        e.preventDefault();
                        zoom(i);
                      }
                    }}
                    style={{ outline: "none", cursor: href ? "zoom-in" : undefined }}
                  >
                    <rect
                      x={x0}
                      y={M.t}
                      width={band}
                      height={ph}
                      fill={hover?.i === i ? "var(--grid)" : "transparent"}
                    />
                    {p.series.map((s, si) => {
                      const v = p.values[i][si];
                      if (v <= 0) return null;
                      const y1 = y(acc + v);
                      const y0 = y(acc);
                      acc += v;
                      const h = Math.max(1, y0 - y1);
                      const dimSeries = focusSeries != null && focusSeries !== si;
                      return (
                        <rect
                          key={s.key}
                          x={bx}
                          y={y0 - h}
                          width={bw}
                          height={h}
                          style={{
                            fill: seriesFill(s.index, s.color),
                            transition: "opacity 120ms",
                          }}
                          opacity={dimSeries ? 0.3 : dimBar ? 0.55 : 1}
                          stroke="var(--bg)"
                          strokeWidth={h > gap * 2 ? gap : 0}
                          onPointerEnter={() => setHover({ i, s: si })}
                          onPointerLeave={() => setHover({ i, s: null })}
                        />
                      );
                    })}
                    {p.showTotals && p.totals[i] > 0 && (
                      <text x={bx + bw / 2} y={y(p.totals[i]) - 6} textAnchor="middle" fontSize="10.5" fontWeight="700">
                        {p.fmtTotals[i]}
                      </text>
                    )}
                    {p.xLabels[i] && (
                      <text
                        x={x0 + band / 2}
                        y={H - M.b + 18}
                        textAnchor="middle"
                        fontSize="10.5"
                        fontWeight={isCurrent ? 800 : 400}
                        className={isCurrent ? undefined : "muted-text"}
                      >
                        {p.xLabels[i]}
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

              {empty && (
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
        </div>
        {tip && (
          <div
            id={tipId}
            role="tooltip"
            ref={tipRef}
            className="pointer-events-none absolute top-2 left-0 z-10 min-w-[190px] max-w-[min(340px,calc(100%_-_8px))] border-2 border-fg bg-bg shadow-hard p-3 font-mono text-xs"
            style={{ visibility: "hidden" }}
          >
            <div className="flex items-baseline justify-between gap-3 pb-2 mb-2 border-b-2 border-fg">
              <span className="font-bold uppercase tracking-wider">{p.headings[tip.i]}</span>
              <span className="font-bold tabular-nums">{p.fmtTotals[tip.i]}</span>
            </div>
            <ul className="grid grid-cols-[minmax(0,1fr)] gap-1">
              {p.series
                .map((s, si) => ({ s, si, v: p.values[tip.i][si] }))
                .filter((r) => r.v > 0)
                .sort((a, b) => b.v - a.v)
                .map(({ s, si, v }) => (
                  <li
                    key={s.key}
                    className={`flex min-w-0 items-center gap-2 ${tip.s != null && tip.s !== si ? "opacity-50" : ""}`}
                  >
                    <span
                      aria-hidden="true"
                      className="inline-block w-2.5 h-2.5 shrink-0"
                      style={{ background: seriesFill(s.index, s.color) }}
                    />
                    <span
                      className={`min-w-0 flex-1 truncate uppercase ${tip.s === si ? "font-extrabold" : "font-bold"}`}
                      title={s.label}
                    >
                      {s.label}
                    </span>
                    <span className="shrink-0 pl-3 tabular-nums">{p.fmtValues[tip.i][si]}</span>
                    <span className="w-9 shrink-0 text-right tabular-nums text-muted">
                      {Math.round((v / p.totals[tip.i]) * 100)}%
                    </span>
                  </li>
                ))}
            </ul>
            {p.hrefs?.[tip.i] && (
              <p className="mt-2 pt-2 border-t-2 border-fg text-[10.5px] font-bold uppercase tracking-wider text-muted">
                {touch ? "Tap again" : "Click"} to zoom in
              </p>
            )}
          </div>
        )}
      </div>

      {p.legend && p.series.length > 0 && (
        <ul className="flex flex-wrap gap-x-5 gap-y-2 mt-4 pt-4 border-t-2 border-fg" aria-label={`${p.title} legend`}>
          {p.series.map((s, si) => (
            <li
              key={s.key}
              className="flex items-center gap-2 font-mono text-xs cursor-default"
              style={{
                opacity: legendHover != null && legendHover !== si ? 0.45 : 1,
                transition: "opacity 120ms",
              }}
              onPointerEnter={() => setLegendHover(si)}
              onPointerLeave={() => setLegendHover(null)}
            >
              <span
                aria-hidden="true"
                className="inline-block w-3 h-3 shrink-0"
                style={{ background: seriesFill(s.index, s.color) }}
              />
              <span className="uppercase font-bold tracking-wider">{s.label}</span>
              <span className="text-muted tabular-nums">{s.total}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
