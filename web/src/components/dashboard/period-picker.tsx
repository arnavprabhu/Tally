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
}: {
  current: PeriodKey;
  metric: string;
  fromDay: string;
  toDay: string;
}) {
  const q = (p: PeriodKey) => {
    const s = new URLSearchParams({ p });
    if (metric !== "api") s.set("m", metric);
    return `/dashboard?${s}`;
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
          action="/dashboard"
          className="absolute right-0 xl:right-auto xl:left-0 mt-2 z-30 panel p-3 grid gap-2 w-[260px]"
        >
          <input type="hidden" name="p" value="custom" />
          {metric !== "api" && <input type="hidden" name="m" value={metric} />}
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
