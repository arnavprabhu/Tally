// SQLite (D1) helpers for raw SQL.
//
// Timestamps are INTEGER epoch milliseconds, so instants are bound as numbers (ms()) and
// "now" is a bound Date.now(). SQLite has no time zone support, so local-time bucketing
// (Postgres `hour AT TIME ZONE tz`) is done with localTime(): the zone's UTC-offset
// segments over the queried range are computed in JS (Intl) and inlined as a CASE, so
// DST changes inside the range bucket exactly like Postgres did.
import { sql, type SQL } from "drizzle-orm";
import { offsetMs, safeTimeZone } from "./time";

/** Epoch ms for binding a Date. */
export const ms = (d: Date | number): number => (typeof d === "number" ? d : d.getTime());

/** Current time in epoch ms as a bound parameter. */
export const nowMs = (): SQL => sql`${Date.now()}`;

const MINUTE = 60_000;
const WEEK = 7 * 86_400_000;

/**
 * [{ from, offset }] — the zone's UTC offset (ms) from each instant on, covering [from, to)
 * with a day of slack either side. Offsets change at most a few times a year, so the range is
 * sampled weekly and each change is located to the minute by bisection.
 */
export function offsetSegments(tzIn: string, from: Date, to: Date): { from: number; offset: number }[] {
  const tz = safeTimeZone(tzIn);
  // Minute-aligned so bisection lands exactly on the transition minute.
  const start = Math.floor((from.getTime() - 86_400_000) / MINUTE) * MINUTE;
  const end = Math.ceil((Math.max(to.getTime(), from.getTime()) + 86_400_000) / MINUTE) * MINUTE;
  let prevT = start;
  let prevOff = tz === "UTC" ? 0 : offsetMs(new Date(start), tz);
  const out = [{ from: -Infinity, offset: prevOff }];
  if (tz === "UTC") return out;
  for (let t = Math.min(start + WEEK, end); ; t = Math.min(t + WEEK, end)) {
    const off = offsetMs(new Date(t), tz);
    if (off !== prevOff) {
      // Bisect (prevT, t] for the first minute at the new offset.
      let lo = prevT;
      let hi = t;
      while (hi - lo > MINUTE) {
        const mid = lo + Math.max(MINUTE, Math.floor((hi - lo) / 2 / MINUTE) * MINUTE);
        if (offsetMs(new Date(mid), tz) === prevOff) lo = mid;
        else hi = mid;
      }
      out.push({ from: hi, offset: off });
      prevOff = off;
    }
    prevT = t;
    if (t >= end) break;
  }
  return out;
}

const FORMATS = { day: "%Y-%m-%d", hour: "%Y-%m-%dT%H" } as const;

/**
 * Local date ('YYYY-MM-DD') or hour ('YYYY-MM-DDTHH') of an epoch-ms column in `tz`, valid for
 * values in [from, to) (and a day either side). Numbers are inlined, not bound, to stay well
 * under D1's 100-parameter limit when the expression appears several times in one query.
 */
export function localTime(col: SQL, tz: string, from: Date, to: Date, unit: keyof typeof FORMATS = "day"): SQL {
  const segs = offsetSegments(tz, from, to);
  const int = (n: number) => sql.raw(String(Math.trunc(n)));
  let shifted: SQL;
  if (segs.length === 1) {
    shifted = segs[0]!.offset === 0 ? sql`${col}` : sql`(${col} + ${int(segs[0]!.offset)})`;
  } else {
    const cases = sql.join(
      segs.slice(1).map((s, i) => sql`WHEN ${col} < ${int(s.from)} THEN ${int(segs[i]!.offset)}`),
      sql` `,
    );
    shifted = sql`(${col} + CASE ${cases} ELSE ${int(segs[segs.length - 1]!.offset)} END)`;
  }
  return sql`strftime(${sql.raw(`'${FORMATS[unit]}'`)}, ${shifted} / 1000, 'unixepoch')`;
}

/**
 * Rows of a JSON array as a derived table — the SQLite stand-in for Postgres
 * `jsonb_to_recordset(…) AS r(col type, …)`. One bound parameter however many rows.
 * Use as `FROM ${jsonRecords(rows, ["a", "b"])} r`.
 */
export function jsonRecords(rows: readonly object[], cols: readonly string[]): SQL {
  const select = cols.map((c) => `json_extract(value, '$.${c}') AS "${c}"`).join(", ");
  return sql`(SELECT ${sql.raw(select)} FROM json_each(${JSON.stringify(rows)}))`;
}

/** `IN (…)` list from a JS array as one JSON parameter: `col IN ${inList(ids)}`. */
export function inList(values: readonly (string | number)[]): SQL {
  return sql`(SELECT value FROM json_each(${JSON.stringify(values)}))`;
}
