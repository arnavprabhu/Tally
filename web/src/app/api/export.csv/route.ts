import { buildUsageCsv, type CsvGroup } from "@/lib/server/csv";
import { jsonError } from "@/lib/server/http";
import { getSessionUser } from "@/lib/server/session";
import { getUserSettings } from "@/lib/server/settings";
import { zonedTimeToUtc } from "@/lib/server/time";

function parseDate(s: string | null, tz: string, endOfDay: boolean): Date | null {
  if (!s) return null;
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s);
  if (m) return zonedTimeToUtc(+m[1]!, +m[2]!, +m[3]! + (endOfDay ? 1 : 0), 0, tz);
  const t = Date.parse(s);
  return Number.isNaN(t) ? null : new Date(t);
}

export async function GET(req: Request) {
  const user = await getSessionUser();
  if (!user) return jsonError(401, "unauthorized");
  const url = new URL(req.url);
  const settings = await getUserSettings(user.id);
  const tz = url.searchParams.get("tz") || settings.timezone;
  const now = new Date();
  const to = parseDate(url.searchParams.get("to"), tz, true) ?? now;
  const from = parseDate(url.searchParams.get("from"), tz, false) ?? new Date(to.getTime() - 30 * 86400_000);
  if (from >= to) return jsonError(400, "from must be before to");
  if (to.getTime() - from.getTime() > 3 * 366 * 86400_000) return jsonError(400, "range too large (max 3 years)");
  const g = url.searchParams.get("group");
  const group: CsvGroup = g === "day" || g === "month" ? g : "hour";
  const { csv, truncated } = await buildUsageCsv(user.id, { from, to, group, timezone: tz });
  const name = `tally-usage-${from.toISOString().slice(0, 10)}-${to.toISOString().slice(0, 10)}.csv`;
  return new Response(csv, {
    headers: {
      "Content-Type": "text/csv; charset=utf-8",
      "Content-Disposition": `attachment; filename="${name}"`,
      "Cache-Control": "private, no-store",
      ...(truncated ? { "X-Tally-Truncated": "1" } : {}),
    },
  });
}
