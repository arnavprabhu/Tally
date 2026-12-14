// Time-zone aware period math (no deps). All instants are UTC Dates; "days" are
// YYYY-MM-DD strings in the user's zone; "hours" are YYYY-MM-DDTHH in the user's zone.

import { MAX_SERIES_DAYS, localDateKey, localParts, zonedTimeToUtc } from "@/lib/server/time";

export type PeriodKey = "today" | "7d" | "30d" | "month" | "all" | "custom";

/** Size of one chart bar. Bucket keys: YYYY-MM-DDTHH, YYYY-MM-DD, YYYY-MM, YYYY (user's zone). */
export type Granularity = "hour" | "day" | "month" | "year";

/** to_char() format producing each granularity's bucket key (constants, safe for sql.raw). */
export const BUCKET_SQL_FORMAT: Record<Granularity, string> = {
  hour: `'YYYY-MM-DD"T"HH24'`,
  day: `'YYYY-MM-DD'`,
  month: `'YYYY-MM'`,
  year: `'YYYY'`,
};

export type Period = {
  key: PeriodKey;
  from: Date; // inclusive (UTC instant of local midnight)
  to: Date; // exclusive
  fromDay: string;
  toDay: string; // inclusive local day
  granularity: Granularity;
  buckets: string[]; // ordered bucket keys
  label: string;
  todayKey: string;
  /**
   * All time only: the year, month or day zoomed into ("2026", "2026-11", "2026-11-05"; also
   * the bucket key of the bar that was clicked), or null for the whole history.
   */
  zoom: string | null;
  /** Bar sizes this range can switch between, coarsest first. Empty when there is no choice. */
  byOptions: Granularity[];
  /** The bar size used when the URL names none. */
  byDefault: Granularity;
};

const DAY_RE = /^\d{4}-\d{2}-\d{2}$/;

export function isValidTimeZone(tz: string): boolean {
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: tz });
    return true;
  } catch {
    return false;
  }
}

export function safeTz(tz: string | null | undefined): string {
  return tz && isValidTimeZone(tz) ? tz : "UTC";
}

/**
 * UTC instant for a local wall-clock time in tz. Shares the DST-safe implementation with the
 * server metrics (skipped local midnights start the day at the transition, repeated wall
 * times take the earlier instant), so dashboard day boundaries match spend/alert math.
 */
export function zonedToUtc(y: number, m: number, d: number, h: number, tz: string): Date {
  return zonedTimeToUtc(y, m, d, h, tz);
}

export function localDay(date: Date, tz: string): string {
  return localDateKey(date, tz);
}

export function localHourKey(date: Date, tz: string): string {
  return `${localDateKey(date, tz)}T${String(localParts(date, tz).hour).padStart(2, "0")}`;
}

/**
 * Local hour keys (YYYY-MM-DDTHH, the same keys the usage SQL buckets by) of every UTC hour
 * in [from, to). A 23-hour DST day yields 23 buckets (no phantom skipped hour); on a 25-hour
 * day the repeated local hour is one bucket holding both hours, matching the SQL grouping.
 */
export function hourBuckets(from: Date, to: Date, tz: string): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  const H = 3_600_000;
  for (let t = Math.ceil(from.getTime() / H) * H, i = 0; t < to.getTime() && i < 48; t += H, i++) {
    const k = localHourKey(new Date(t), tz);
    if (!seen.has(k)) {
      seen.add(k);
      out.push(k);
    }
  }
  return out;
}

export function dayStartUtc(day: string, tz: string): Date {
  const [y, m, d] = day.split("-").map(Number);
  return zonedToUtc(y, m, d, 0, tz);
}

export function addDays(day: string, n: number): string {
  const [y, m, d] = day.split("-").map(Number);
  const t = new Date(Date.UTC(y, m - 1, d + n));
  return t.toISOString().slice(0, 10);
}

export function daysBetween(fromDay: string, toDay: string): string[] {
  const out: string[] = [];
  let cur = fromDay;
  for (let i = 0; i < MAX_SERIES_DAYS && cur <= toDay; i++) {
    out.push(cur);
    cur = addDays(cur, 1);
  }
  return out;
}

/** Calendar months (YYYY-MM) touched by [fromDay, toDay]. */
export function monthsBetween(fromDay: string, toDay: string): string[] {
  const out: string[] = [];
  let y = Number(fromDay.slice(0, 4));
  let m = Number(fromDay.slice(5, 7));
  const end = toDay.slice(0, 7);
  for (let i = 0; i < 2400; i++) {
    const k = `${y}-${String(m).padStart(2, "0")}`;
    if (k > end) break;
    out.push(k);
    if (++m > 12) {
      m = 1;
      y++;
    }
  }
  return out;
}

/** Calendar years (YYYY) touched by [fromDay, toDay]. */
export function yearsBetween(fromDay: string, toDay: string): string[] {
  const out: string[] = [];
  const end = Number(toDay.slice(0, 4));
  for (let y = Number(fromDay.slice(0, 4)); y <= end && out.length < 200; y++) out.push(String(y));
  return out;
}

const ZOOM_RE = /^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?$/;
const MONTH_NAMES = [
  "January", "February", "March", "April", "May", "June",
  "July", "August", "September", "October", "November", "December",
];

/** First and last local day of a zoom key (a year, a month or a day), or null if it isn't one. */
export function zoomRange(zoom: string): { fromDay: string; toDay: string } | null {
  const m = ZOOM_RE.exec(zoom);
  if (!m) return null;
  const y = Number(m[1]);
  if (!m[2]) return { fromDay: `${m[1]}-01-01`, toDay: `${m[1]}-12-31` };
  const mo = Number(m[2]);
  if (mo < 1 || mo > 12) return null;
  const last = new Date(Date.UTC(y, mo, 0)).getUTCDate();
  if (!m[3]) return { fromDay: `${m[1]}-${m[2]}-01`, toDay: `${m[1]}-${m[2]}-${String(last).padStart(2, "0")}` };
  const d = Number(m[3]);
  if (d < 1 || d > last) return null;
  return { fromDay: zoom, toDay: zoom };
}

/** The path from the whole history down to a zoom key: 2026 › November › 5. */
export function zoomCrumbs(zoom: string | null): { zoom: string | null; label: string }[] {
  const out: { zoom: string | null; label: string }[] = [{ zoom: null, label: "All time" }];
  if (!zoom) return out;
  out.push({ zoom: zoom.slice(0, 4), label: zoom.slice(0, 4) });
  if (zoom.length >= 7) out.push({ zoom: zoom.slice(0, 7), label: MONTH_NAMES[Number(zoom.slice(5, 7)) - 1] });
  if (zoom.length >= 10) out.push({ zoom, label: String(Number(zoom.slice(8, 10))) });
  return out;
}

function zoomLabel(zoom: string): string {
  if (zoom.length === 4) return zoom;
  const month = MONTH_NAMES[Number(zoom.slice(5, 7)) - 1];
  if (zoom.length === 7) return `${month} ${zoom.slice(0, 4)}`;
  return `${month} ${Number(zoom.slice(8, 10))}, ${zoom.slice(0, 4)}`;
}

/**
 * Query params that name this period, for links between dashboard pages. The default period
 * (last 30 days) needs none.
 */
export function periodParams(period: Period): Record<string, string> {
  if (period.key === "30d") return {};
  if (period.key === "custom") return { p: "custom", from: period.fromDay, to: period.toDay };
  const out: Record<string, string> = { p: period.key };
  if (period.zoom) out.z = period.zoom;
  if (period.byOptions.length && period.granularity !== period.byDefault) out.by = period.granularity;
  return out;
}

type SP = Record<string, string | string[] | undefined>;
const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v);

/** Is this the all-time period? (The caller then looks up `firstDay` for resolvePeriod.) */
export function isAllTime(sp: SP): boolean {
  return one(sp.p) === "all";
}

/**
 * `firstDay` (local YYYY-MM-DD of the user's earliest usage) bounds the "all" period;
 * without it "all" falls back to the last 30 days.
 *
 * All time is drawn coarse and zoomed into: one bar per month (per year past three years of
 * history), `z` narrows the range to one year, month or day of it, and `by` picks another
 * bar size where the range allows one.
 */
export function resolvePeriod(sp: SP, tz: string, now: Date, opts: { firstDay?: string | null } = {}): Period {
  const raw = one(sp.p) ?? "30d";
  const key: PeriodKey = (["today", "7d", "30d", "month", "all", "custom"] as const).includes(
    raw as PeriodKey,
  )
    ? (raw as PeriodKey)
    : "30d";
  const today = localDay(now, tz);
  let fromDay = today;
  let toDay = today;
  let label = "";
  let zoom: string | null = null;
  switch (key) {
    case "today":
      label = "Today";
      break;
    case "7d":
      fromDay = addDays(today, -6);
      label = "Last 7 days";
      break;
    case "30d":
      fromDay = addDays(today, -29);
      label = "Last 30 days";
      break;
    case "month":
      fromDay = today.slice(0, 8) + "01";
      label = "This month";
      break;
    case "all": {
      fromDay = opts.firstDay && DAY_RE.test(opts.firstDay) && opts.firstDay <= today ? opts.firstDay : addDays(today, -29);
      label = "All time";
      // A zoom is the part of the history inside that year / month / day; one that misses the
      // history entirely is ignored.
      const z = one(sp.z);
      const zr = z ? zoomRange(z) : null;
      if (z && zr) {
        const f = zr.fromDay > fromDay ? zr.fromDay : fromDay;
        const t = zr.toDay < today ? zr.toDay : today;
        if (f <= t) {
          fromDay = f;
          toDay = t;
          zoom = z;
          label = zoomLabel(z);
        }
      }
      break;
    }
    case "custom": {
      const f = one(sp.from);
      const t = one(sp.to);
      fromDay = f && DAY_RE.test(f) ? f : addDays(today, -29);
      toDay = t && DAY_RE.test(t) ? t : today;
      if (toDay < fromDay) [fromDay, toDay] = [toDay, fromDay];
      // cap at ~1 year
      if (daysBetween(fromDay, toDay).length >= 366) fromDay = addDays(toDay, -365);
      label = `${fromDay} → ${toDay}`;
      break;
    }
  }
  const from = dayStartUtc(fromDay, tz);
  const to = dayStartUtc(addDays(toDay, 1), tz);
  const singleDay = fromDay === toDay;
  const byOptions: Granularity[] = [];
  let byDefault: Granularity = singleDay ? "hour" : "day";
  if (key === "all" && !singleDay) {
    // Only bar sizes that give at least two bars, and never one coarser than the zoom itself.
    const months = monthsBetween(fromDay, toDay).length;
    if (!zoom && yearsBetween(fromDay, toDay).length > 1) byOptions.push("year");
    if ((!zoom || zoom.length === 4) && months > 1) byOptions.push("month");
    if (byOptions.length) {
      const days = Math.round((Date.UTC(+toDay.slice(0, 4), +toDay.slice(5, 7) - 1, +toDay.slice(8, 10)) - Date.UTC(+fromDay.slice(0, 4), +fromDay.slice(5, 7) - 1, +fromDay.slice(8, 10))) / 86_400_000) + 1;
      if (days <= MAX_SERIES_DAYS) byOptions.push("day");
      byDefault = byOptions.includes("year") && months > 36 ? "year" : "month";
    }
  }
  const by = one(sp.by) as Granularity | undefined;
  const granularity: Granularity = by && byOptions.includes(by) ? by : byDefault;
  const buckets =
    granularity === "hour"
      ? hourBuckets(from, to, tz)
      : granularity === "day"
        ? daysBetween(fromDay, toDay)
        : granularity === "month"
          ? monthsBetween(fromDay, toDay)
          : yearsBetween(fromDay, toDay);
  const todayKey =
    granularity === "hour"
      ? localHourKey(now, tz)
      : today.slice(0, granularity === "day" ? 10 : granularity === "month" ? 7 : 4);
  return {
    key,
    from,
    to,
    fromDay,
    toDay,
    granularity,
    buckets,
    label,
    todayKey,
    zoom,
    byOptions,
    byDefault,
  };
}

/** ISO week key like 2026-W44 (for display only). */
export function shortDayLabel(day: string): string {
  const [, m, d] = day.split("-").map(Number);
  const mon = ["JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"][
    m - 1
  ];
  return `${mon} ${String(d).padStart(2, "0")}`;
}

/** Request-time clock for server components (called after a dynamic API, so it's per-request). */
export function nowMs(): number {
  return Date.now();
}
