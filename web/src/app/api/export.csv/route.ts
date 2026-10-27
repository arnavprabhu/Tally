import { buildUsageCsv, type CsvGroup } from "@/lib/server/csv";
import { jsonError } from "@/lib/server/http";
import { rateLimit } from "@/lib/server/rate-limit";
import { getSessionUser } from "@/lib/server/session";
import { getUserSettings } from "@/lib/server/settings";
import { safeTimeZone, zonedTimeToUtc } from "@/lib/server/time";

/** Exports per user per minute (each can aggregate up to 3 years of hourly rows). */
const EXPORTS_PER_MINUTE = 10;
const NO_STORE = { "Cache-Control": "private, no-store" };

function parseDate(s: string | null, tz: string, endOfDay: boolean): Date | null {
  if (!s) return null;
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s);
  if (m) return zonedTimeToUtc(+m[1]!, +m[2]!, +m[3]! + (endOfDay ? 1 : 0), 0, tz);
  const t = Date.parse(s);
  return Number.isNaN(t) ? null : new Date(t);
}

export async function GET(req: Request) {
  const user = await getSessionUser();
  if (!user) return jsonError(401, "unauthorized", undefined, NO_STORE);
  const rl = await rateLimit(`export-csv:${user.id}`, EXPORTS_PER_MINUTE, 60_000);
  if (!rl.ok) return jsonError(429, "rate_limited", undefined, { ...NO_STORE, "Retry-After": String(rl.retryAfter) });
  const url = new URL(req.url);
  // Validate tz before any date math: zonedTimeToUtc throws (500) on an unknown zone.
  const tzParam = url.searchParams.get("tz");
  if (tzParam && safeTimeZone(tzParam) !== tzParam) return jsonError(400, "invalid tz", undefined, NO_STORE);
  // The settings timezone is already passed through safeTimeZone.
  const tz = tzParam || (await getUserSettings(user.id)).timezone;
  const now = new Date();
  const to = parseDate(url.searchParams.get("to"), tz, true) ?? now;
  const from = parseDate(url.searchParams.get("from"), tz, false) ?? new Date(to.getTime() - 30 * 86400_000);
  if (Number.isNaN(from.getTime()) || Number.isNaN(to.getTime())) return jsonError(400, "invalid date", undefined, NO_STORE);
  if (from >= to) return jsonError(400, "from must be before to", undefined, NO_STORE);
  if (to.getTime() - from.getTime() > 3 * 366 * 86400_000)
    return jsonError(400, "range too large (max 3 years)", undefined, NO_STORE);
  const g = url.searchParams.get("group");
  const group: CsvGroup = g === "day" || g === "month" ? g : "hour";
  const { csv, truncated } = await buildUsageCsv(user.id, { from, to, group, timezone: tz });
  const name = `tally-usage-${from.toISOString().slice(0, 10)}-${to.toISOString().slice(0, 10)}.csv`;
  return new Response(csv, {
    headers: {
      "Content-Type": "text/csv; charset=utf-8",
      "Content-Disposition": `attachment; filename="${name}"`,
      ...NO_STORE,
      ...(truncated ? { "X-Tally-Truncated": "1" } : {}),
    },
  });
}
