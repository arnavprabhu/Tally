/** Percent meter: 2px frame, solid fill, tick marks at 25/50/75%; ≥80% turns accent, ≥100% red hatch. */
export function Meter({
  percent,
  label,
  size = "md",
}: {
  percent: number | null;
  label: string;
  size?: "sm" | "md" | "lg";
}) {
  const h = size === "lg" ? "h-7" : size === "sm" ? "h-3" : "h-5";
  if (percent == null) {
    return (
      <div className={`${h} border-2 border-fg hatch-faint`} role="img" aria-label={`${label}: unknown`} />
    );
  }
  const p = Math.max(0, Math.min(100, percent));
  const over = percent >= 100;
  const hot = percent >= 80;
  return (
    <div
      className={`relative ${h} border-2 border-fg bg-bg`}
      role="meter"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(percent)}
    >
      <div className={`absolute inset-y-0 left-0 ${over ? "hatch-danger" : hot ? "bg-accent" : "bg-fg"}`} style={{ width: `${p}%` }} />
      {[25, 50, 75].map((t) => (
        <div
          key={t}
          className="absolute -top-[2px] w-[2px] h-[5px] bg-fg"
          style={{ left: `calc(${t}% - 1px)` }}
          aria-hidden="true"
        />
      ))}
      {p < 99 && (
        <div className="absolute inset-y-0 w-[2px] bg-fg" style={{ left: `calc(${p}% - 1px)` }} aria-hidden="true" />
      )}
    </div>
  );
}

/** Thin share bar used in breakdown tables. */
export function ShareBar({ share, fill }: { share: number; fill?: string }) {
  const p = Math.max(0, Math.min(1, share)) * 100;
  return (
    <div className="flex items-center gap-2 min-w-[110px]">
      <svg className="chart flex-1 h-3 border-[1.5px] border-fg" preserveAspectRatio="none" viewBox="0 0 100 10" aria-hidden="true">
        <rect x="0" y="0" width={p} height="10" style={{ fill: fill ?? "currentColor" }} />
        {p > 0 && p < 100 && <line x1={p} x2={p} y1="0" y2="10" stroke="currentColor" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />}
      </svg>
      <span className="w-10 text-right tabular-nums text-xs">{p >= 10 ? p.toFixed(0) : p.toFixed(1)}%</span>
    </div>
  );
}
