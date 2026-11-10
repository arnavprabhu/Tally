import Link from "next/link";
import type { PeriodKey } from "@/lib/data/period";

const OPTS: { key: PeriodKey; label: string }[] = [
  { key: "today", label: "Today" },
  { key: "7d", label: "7D" },
  { key: "30d", label: "30D" },
  { key: "month", label: "Month" },
  { key: "all", label: "All time" },
];

export function PeriodPicker({
  current,
  metric,
  fromDay,
  toDay,
  basePath = "/dashboard",
  keep = {},
}: {
  current: PeriodKey;
  metric: string;
  fromDay: string;
  toDay: string;
  /** Page the picker links to. */
  basePath?: string;
  /** Extra query params to carry across period changes (e.g. sort / grouping). */
  keep?: Record<string, string>;
}) {
  const q = (p: PeriodKey) => {
    const s = new URLSearchParams({ p });
    if (metric !== "api") s.set("m", metric);
    for (const [k, v] of Object.entries(keep)) s.set(k, v);
    return `${basePath}?${s}`;
  };
  return (
    <div className="flex flex-wrap items-stretch gap-3">
      <nav className="seg" aria-label="Period">
        {OPTS.map((o) => (
          <Link key={o.key} href={q(o.key)} aria-current={current === o.key ? "page" : undefined} scroll={false}>
            {o.label}
          </Link>
        ))}
      </nav>
      <details className="relative group">
        <summary
          className="seg list-none [&::-webkit-details-marker]:hidden cursor-pointer"
          aria-label="Custom range"
        >
          <span aria-current={current === "custom" ? "true" : undefined}>
            {current === "custom" ? `${fromDay} → ${toDay}` : "Custom ▾"}
          </span>
        </summary>
        <form
          method="get"
          action={basePath}
          className="absolute right-0 xl:right-auto xl:left-0 mt-2 z-30 panel p-3 grid gap-2 w-[260px]"
        >
          <input type="hidden" name="p" value="custom" />
          {metric !== "api" && <input type="hidden" name="m" value={metric} />}
          {Object.entries(keep).map(([k, v]) => (
            <input key={k} type="hidden" name={k} value={v} />
          ))}
          <label className="grid gap-1">
            <span className="label">From</span>
            <input type="date" name="from" defaultValue={fromDay} className="input input-sm" required />
          </label>
          <label className="grid gap-1">
            <span className="label">To</span>
            <input type="date" name="to" defaultValue={toDay} className="input input-sm" required />
          </label>
          <button type="submit" className="btn btn-sm btn-primary mt-1">
            Apply
          </button>
        </form>
      </details>
    </div>
  );
}
