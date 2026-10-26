// Weekly summary email (sent by the daily cron on Mondays).
import { sql } from "drizzle-orm";
import { queryRows, num } from "./db-util";
import { sendEmail } from "./email";
import { getSpendByProvider, getSpendTotals } from "./metrics";
import { getUserSettings } from "./settings";
import { periodRange } from "./time";
import { getAppUrl } from "./url";

const usd = (n: number) => `$${n.toFixed(2)}`;
const fmtInt = (n: number) => Math.round(n).toLocaleString("en-US");

export async function buildWeeklySummary(userId: string, now = new Date()) {
  const settings = await getUserSettings(userId);
  const thisWeek = periodRange("week", now, settings.timezone);
  // Previous full ISO week.
  const prev = periodRange("week", new Date(thisWeek.start.getTime() - 3600_000), settings.timezone);
  const opts = { from: prev.start, to: prev.end, timezone: settings.timezone, now };
  const [totals, providers, tok] = await Promise.all([
    getSpendTotals(userId, opts),
    getSpendByProvider(userId, opts),
    queryRows<{ tokens: string | null; requests: string | null }>(sql`
      SELECT sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens + reasoning_tokens)::text AS tokens,
             sum(requests)::text AS requests
      FROM usage_hourly WHERE user_id = ${userId}
        AND hour >= ${prev.start.toISOString()}::timestamptz AND hour < ${prev.end.toISOString()}::timestamptz`),
  ]);
  const tokens = num(tok[0]?.tokens);
  const requests = num(tok[0]?.requests);
  const lines = [
    `Your AI usage for ${prev.key} (${prev.start.toISOString().slice(0, 10)} → ${new Date(prev.end.getTime() - 1).toISOString().slice(0, 10)}):`,
    "",
    `Real spend:       ${usd(totals.realUsd)}`,
    `API-equivalent:   ${usd(totals.apiEquivUsd)}`,
    `Tokens:           ${fmtInt(tokens)}`,
    `Requests:         ${fmtInt(requests)}`,
  ];
  if (providers.length) {
    lines.push("", "By provider (real / API-equiv):");
    for (const p of providers.slice(0, 10))
      lines.push(`  ${p.provider.padEnd(14)} ${usd(p.realUsd).padStart(10)} / ${usd(p.apiEquivUsd)}`);
  }
  lines.push("", `Dashboard: ${getAppUrl()}/dashboard`, `Turn off weekly summaries: ${getAppUrl()}/dashboard/settings`);
  return { subject: `Tally weekly summary — ${prev.key}: ${usd(totals.realUsd)} real / ${usd(totals.apiEquivUsd)} API-equiv`, text: lines.join("\n"), tokens, totals };
}

export async function sendWeeklySummaries(now = new Date()): Promise<{ users: number; sent: number }> {
  const users = await queryRows<{ id: string; email: string }>(sql`
    SELECT u.id, u.email FROM "user" u JOIN user_settings s ON s.user_id = u.id WHERE s.weekly_summary = true`);
  let sent = 0;
  for (const u of users) {
    try {
      const s = await buildWeeklySummary(u.id, now);
      const r = await sendEmail({ to: u.email, subject: s.subject, text: s.text });
      if (r.ok) sent++;
    } catch (e) {
      console.error("[summary] failed for user", u.id, e instanceof Error ? e.message : e);
    }
  }
  return { users: users.length, sent };
}
