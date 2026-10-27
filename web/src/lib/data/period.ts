// Time-zone aware period math (no deps). All instants are UTC Dates; "days" are
// YYYY-MM-DD strings in the user's zone; "hours" are YYYY-MM-DDTHH in the user's zone.

import { MAX_SERIES_DAYS, localDateKey, localParts, zonedTimeToUtc } from "@/lib/server/time";

export type PeriodKey = "today" | "7d" | "30d" | "month" | "all" | "custom";

export type Period = {
  key: PeriodKey;
  from: Date; // inclusive (UTC instant of local midnight)
  to: Date; // exclusive
  fromDay: string;
  toDay: string; // inclusive local day
  granularity: "hour" | "day";
  buckets: string[]; // ordered bucket keys
  label: string;
  todayKey: string;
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

type SP = Record<string, string | string[] | undefined>;
const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v);

/** Is this the all-time period? (The caller then looks up `firstDay` for resolvePeriod.) */
export function isAllTime(sp: SP): boolean {
  return one(sp.p) === "all";
}

/**
 * `firstDay` (local YYYY-MM-DD of the user's earliest usage) bounds the "all" period;
 * without it "all" falls back to the last 30 days.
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
    case "all":
      fromDay = opts.firstDay && DAY_RE.test(opts.firstDay) && opts.firstDay <= today ? opts.firstDay : addDays(today, -29);
      label = "All time";
      break;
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
  const granularity = singleDay ? "hour" : "day";
  const buckets = singleDay
    ? hourBuckets(from, to, tz)
    : daysBetween(fromDay, toDay);
  return {
    key,
    from,
    to,
    fromDay,
    toDay,
    granularity,
    buckets,
    label,
    todayKey: singleDay ? localHourKey(now, tz) : today,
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
