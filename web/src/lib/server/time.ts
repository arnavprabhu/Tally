// Timezone helpers without external libs (Intl-based).

export function safeTimeZone(tz?: string | null): string {
  if (!tz) return "UTC";
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: tz });
    return tz;
  } catch {
    return "UTC";
  }
}

const dtfCache = new Map<string, Intl.DateTimeFormat>();
function dtf(tz: string) {
  let f = dtfCache.get(tz);
  if (!f) {
    f = new Intl.DateTimeFormat("en-US", {
      timeZone: tz,
      hourCycle: "h23",
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    });
    dtfCache.set(tz, f);
  }
  return f;
}

export type LocalParts = { year: number; month: number; day: number; hour: number; minute: number; second: number };

export function localParts(date: Date, tz: string): LocalParts {
  const p: Record<string, string> = {};
  for (const x of dtf(tz).formatToParts(date)) p[x.type] = x.value;
  return {
    year: +p.year!,
    month: +p.month!,
    day: +p.day!,
    hour: +p.hour! % 24,
    minute: +p.minute!,
    second: +p.second!,
  };
}

function offsetMs(date: Date, tz: string): number {
  const p = localParts(date, tz);
  const asUtc = Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second);
  return asUtc - Math.floor(date.getTime() / 1000) * 1000;
}

/** UTC instant for a wall-clock time in `tz`. Month/day may overflow (Date.UTC semantics). */
export function zonedTimeToUtc(year: number, month: number, day: number, hour: number, tz: string): Date {
  const guess = Date.UTC(year, month - 1, day, hour);
  const off1 = offsetMs(new Date(guess), tz);
  let t = guess - off1;
  const off2 = offsetMs(new Date(t), tz);
  if (off2 !== off1) t = guess - off2;
  return new Date(t);
}

const pad = (n: number) => String(n).padStart(2, "0");

export function localDateKey(date: Date, tz: string): string {
  const p = localParts(date, tz);
  return `${p.year}-${pad(p.month)}-${pad(p.day)}`;
}

/** ISO-8601 week-year and week number for a calendar date. */
export function isoWeek(year: number, month: number, day: number): { year: number; week: number } {
  const d = new Date(Date.UTC(year, month - 1, day));
  const dow = d.getUTCDay() || 7;
  d.setUTCDate(d.getUTCDate() + 4 - dow);
  const yStart = Date.UTC(d.getUTCFullYear(), 0, 1);
  const week = Math.ceil(((d.getTime() - yStart) / 86400000 + 1) / 7);
  return { year: d.getUTCFullYear(), week };
}

export type Period = "day" | "week" | "month";

/** Current period window in the user's timezone + its alert period_key. */
export function periodRange(period: Period, now: Date, tzIn: string): { start: Date; end: Date; key: string } {
  const tz = safeTimeZone(tzIn);
  const p = localParts(now, tz);
  if (period === "day") {
    return {
      start: zonedTimeToUtc(p.year, p.month, p.day, 0, tz),
      end: zonedTimeToUtc(p.year, p.month, p.day + 1, 0, tz),
      key: `${p.year}-${pad(p.month)}-${pad(p.day)}`,
    };
  }
  if (period === "week") {
    const dow = new Date(Date.UTC(p.year, p.month - 1, p.day)).getUTCDay() || 7;
    const mondayDay = p.day - (dow - 1);
    const w = isoWeek(p.year, p.month, p.day);
    return {
      start: zonedTimeToUtc(p.year, p.month, mondayDay, 0, tz),
      end: zonedTimeToUtc(p.year, p.month, mondayDay + 7, 0, tz),
      key: `${w.year}-W${pad(w.week)}`,
    };
  }
  return {
    start: zonedTimeToUtc(p.year, p.month, 1, 0, tz),
    end: zonedTimeToUtc(p.year, p.month + 1, 1, 0, tz),
    key: `${p.year}-${pad(p.month)}`,
  };
}

/** Local calendar days overlapping [from, to) in tz: [{key, start, end}]. Capped at 1000 days. */
export function daysInRange(from: Date, to: Date, tzIn: string): { key: string; start: Date; end: Date }[] {
  const tz = safeTimeZone(tzIn);
  const out: { key: string; start: Date; end: Date }[] = [];
  const p = localParts(from, tz);
  for (let i = 0; i < 1000; i++) {
    const start = zonedTimeToUtc(p.year, p.month, p.day + i, 0, tz);
    if (start >= to) break;
    const end = zonedTimeToUtc(p.year, p.month, p.day + i + 1, 0, tz);
    out.push({ key: localDateKey(start, tz), start, end });
  }
  return out;
}
