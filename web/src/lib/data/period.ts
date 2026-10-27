// Time-zone aware period math (no deps). All instants are UTC Dates; "days" are
// YYYY-MM-DD strings in the user's zone; "hours" are YYYY-MM-DDTHH in the user's zone.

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

/** Local wall-clock parts of an instant in a zone. */
function parts(date: Date, tz: string) {
  const f = new Intl.DateTimeFormat("en-US", {
    timeZone: tz,
    hourCycle: "h23",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
  const o: Record<string, number> = {};
  for (const p of f.formatToParts(date)) if (p.type !== "literal") o[p.type] = Number(p.value);
  return { y: o.year, m: o.month, d: o.day, h: o.hour % 24, min: o.minute, s: o.second };
}

/** Offset (ms) of zone at instant: local wall time − UTC. */
function offsetMs(date: Date, tz: string): number {
  const p = parts(date, tz);
  const asUtc = Date.UTC(p.y, p.m - 1, p.d, p.h, p.min, p.s);
  return asUtc - Math.floor(date.getTime() / 1000) * 1000;
}

/** UTC instant for a local wall-clock time in tz. */
export function zonedToUtc(y: number, m: number, d: number, h: number, tz: string): Date {
  const guess = Date.UTC(y, m - 1, d, h);
  let t = guess - offsetMs(new Date(guess), tz);
  const o2 = offsetMs(new Date(t), tz);
  t = guess - o2;
  return new Date(t);
}

export function localDay(date: Date, tz: string): string {
  const p = parts(date, tz);
  return `${p.y}-${String(p.m).padStart(2, "0")}-${String(p.d).padStart(2, "0")}`;
}

export function localHourKey(date: Date, tz: string): string {
  const p = parts(date, tz);
  return `${localDay(date, tz)}T${String(p.h).padStart(2, "0")}`;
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
  for (let i = 0; i < 400 && cur <= toDay; i++) {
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
    ? Array.from({ length: 24 }, (_, h) => `${fromDay}T${String(h).padStart(2, "0")}`)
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
