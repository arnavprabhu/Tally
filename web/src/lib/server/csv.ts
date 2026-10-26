// CSV export of usage_hourly joined with device names + account labels.
import { sql } from "drizzle-orm";
import { queryRows } from "./db-util";
import { safeTimeZone } from "./time";

export const CSV_MAX_ROWS = 200_000;
export type CsvGroup = "hour" | "day" | "month";

export const CSV_COLUMNS = [
  "period_start",
  "device",
  "provider",
  "account",
  "model",
  "project",
  "source",
  "input_tokens",
  "output_tokens",
  "cache_read_tokens",
  "cache_write_tokens",
  "reasoning_tokens",
  "requests",
  "cost_usd",
] as const;

/** RFC 4180 cell; text cells starting with = + - @ are prefixed with ' (CSV/formula injection). */
export function csvCell(v: unknown): string {
  if (v === null || v === undefined) return "";
  if (typeof v === "number") return Number.isFinite(v) ? String(v) : "";
  let s = v instanceof Date ? v.toISOString() : String(v);
  if (/^[=+\-@\t\r]/.test(s) && !/^-?\d+(\.\d+)?$/.test(s)) s = `'${s}`;
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

export function toCsv(header: readonly string[], rows: unknown[][]): string {
  const lines = [header.map(csvCell).join(",")];
  for (const r of rows) lines.push(r.map(csvCell).join(","));
  return lines.join("\r\n") + "\r\n";
}

export async function buildUsageCsv(
  userId: string,
  opts: { from: Date; to: Date; group?: CsvGroup; timezone?: string },
): Promise<{ csv: string; rows: number; truncated: boolean }> {
  const tz = safeTimeZone(opts.timezone);
  const group = opts.group ?? "hour";
  const period =
    group === "hour"
      ? sql`to_char(u.hour AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:00:00"Z"')`
      : group === "day"
        ? sql`to_char((u.hour AT TIME ZONE ${tz})::date, 'YYYY-MM-DD')`
        : sql`to_char((u.hour AT TIME ZONE ${tz})::date, 'YYYY-MM')`;
  const rows = await queryRows<Record<string, unknown>>(sql`
    SELECT ${period} AS period_start,
           COALESCE(d.name, '') AS device, u.provider,
           COALESCE(NULLIF(pa.label, ''), u.account_key) AS account,
           u.model, u.project, u.source,
           sum(u.input_tokens)::text AS input_tokens, sum(u.output_tokens)::text AS output_tokens,
           sum(u.cache_read_tokens)::text AS cache_read_tokens, sum(u.cache_write_tokens)::text AS cache_write_tokens,
           sum(u.reasoning_tokens)::text AS reasoning_tokens, sum(u.requests)::text AS requests,
           round(sum(u.cost_usd), 6)::text AS cost_usd
    FROM usage_hourly u
    LEFT JOIN devices d ON d.id = u.device_id
    LEFT JOIN provider_accounts pa ON pa.id = u.provider_account_id
    WHERE u.user_id = ${userId} AND u.hour >= ${opts.from.toISOString()}::timestamptz AND u.hour < ${opts.to.toISOString()}::timestamptz
    GROUP BY 1, 2, 3, 4, 5, 6, 7
    ORDER BY 1, 3, 2, 4, 5, 6, 7
    LIMIT ${CSV_MAX_ROWS + 1}`);
  const truncated = rows.length > CSV_MAX_ROWS;
  const data = (truncated ? rows.slice(0, CSV_MAX_ROWS) : rows).map((r) => CSV_COLUMNS.map((c) => r[c]));
  return { csv: toCsv(CSV_COLUMNS, data), rows: data.length, truncated };
}
