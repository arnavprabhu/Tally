import Link from "next/link";
import { zoomCrumbs, type Granularity, type Period } from "@/lib/data/period";

const BY_LABEL: Record<Granularity, string> = { year: "Year", month: "Month", day: "Day", hour: "Hour" };

/**
 * All-time zoom controls, shown above a chart: the path zoomed into (each step links back
 * out to it) and the bar-size switch. Renders nothing for the other periods.
 * `href` builds a link to the current page with some query params changed (null = removed).
 */
export function ZoomBar({
  period,
  href,
}: {
  period: Period;
  href: (patch: Record<string, string | null>) => string;
}) {
  if (period.key !== "all") return null;
  const crumbs = zoomCrumbs(period.zoom);
  const drillable = period.granularity !== "hour";
  if (crumbs.length === 1 && !period.byOptions.length && !drillable) return null;
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 mb-4">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 min-w-0">
        <nav aria-label="Zoom" className="font-mono text-xs font-bold uppercase tracking-wider">
          <ol className="flex flex-wrap items-center gap-x-2">
            {crumbs.map((c, i) => {
              const last = i === crumbs.length - 1;
              return (
                <li key={c.zoom ?? "all"} className="flex items-center gap-x-2">
                  {i > 0 && (
                    <span aria-hidden="true" className="text-muted">
                      ›
                    </span>
                  )}
                  {last ? (
                    <span aria-current="page">{c.label}</span>
                  ) : (
                    <Link href={href({ z: c.zoom, by: null })} scroll={false} className="text-muted underline underline-offset-4 hover:text-fg">
                      {c.label}
                    </Link>
                  )}
                </li>
              );
            })}
          </ol>
        </nav>
        {drillable && <span className="eyebrow">Click a bar to zoom in</span>}
      </div>
      {period.byOptions.length > 1 && (
        <nav className="seg" aria-label="Bar size">
          {period.byOptions.map((g) => (
            <Link
              key={g}
              href={href({ by: g === period.byDefault ? null : g })}
              aria-current={period.granularity === g ? "page" : undefined}
              scroll={false}
            >
              {BY_LABEL[g]}
            </Link>
          ))}
        </nav>
      )}
    </div>
  );
}
