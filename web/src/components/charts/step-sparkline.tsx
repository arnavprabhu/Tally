/** Step-line sparkline (H/V segments only — no curves) with hatched area. */
export function StepSparkline({
  points,
  from,
  to,
  max = 100,
  width = 220,
  height = 44,
  label,
}: {
  points: { t: number; v: number }[];
  from: number;
  to: number;
  max?: number;
  width?: number;
  height?: number;
  label: string;
}) {
  if (points.length === 0) {
    return (
      <div
        className="hatch-faint border-2 border-fg flex items-center justify-center font-mono text-[10px] uppercase tracking-widest text-muted"
        style={{ width: "100%", maxWidth: width, height }}
      >
        No history
      </div>
    );
  }
  const top = Math.max(max, ...points.map((p) => p.v)) || 1;
  const span = Math.max(1, to - from);
  const x = (t: number) => ((Math.min(Math.max(t, from), to) - from) / span) * width;
  const y = (v: number) => height - 2 - (Math.max(0, v) / top) * (height - 4);

  let d = `M${x(points[0].t).toFixed(1)} ${y(points[0].v).toFixed(1)}`;
  for (let i = 1; i < points.length; i++) {
    d += ` H${x(points[i].t).toFixed(1)} V${y(points[i].v).toFixed(1)}`;
  }
  d += ` H${width}`;
  const area = `${d} V${height} H${x(points[0].t).toFixed(1)} Z`;
  const last = points[points.length - 1];

  return (
    <svg
      className="chart block border-2 border-fg"
      style={{ width: "100%", maxWidth: width, height }}
      viewBox={`0 0 ${width} ${height}`}
      preserveAspectRatio="none"
      role="img"
      aria-label={`${label}: ${points.length} samples, latest ${Math.round(last.v)}${max === 100 ? "%" : ""}`}
    >
      {max === 100 && (
        <>
          <line x1="0" x2={width} y1={y(80)} y2={y(80)} className="gridline" strokeDasharray="3 3" vectorEffect="non-scaling-stroke" />
          <line x1="0" x2={width} y1={y(50)} y2={y(50)} className="gridline" strokeDasharray="3 3" vectorEffect="non-scaling-stroke" />
        </>
      )}
      <path d={area} style={{ fill: "url(#tp-rdiag)" }} opacity="0.55" />
      <path d={d} fill="none" stroke="currentColor" strokeWidth="2" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}
