// Weekly summary email (sent by the daily cron on Mondays at 12:00 UTC, when the previous
// week has ended in every time zone from UTC-12 to UTC+14).
import { sql } from "drizzle-orm";
import { execute, queryRows } from "./db-util";
import { sendEmail } from "./email";
import { getSpendByProvider, getSpendTotals, getUsageCounts } from "./metrics";
import { getUserSettings } from "./settings";
import { periodRange, safeTimeZone } from "./time";
import { sha256Hex } from "./tokens";
import { getAppUrl } from "./url";

const usd = (n: number) => `$${n.toFixed(2)}`;
const fmtInt = (n: number) => Math.round(n).toLocaleString("en-US");

/** The previous full ISO week in the user's timezone (the week a summary sent at `now` covers). */
export function summaryWeek(now: Date, timezone: string) {
  const thisWeek = periodRange("week", now, timezone);
  return periodRange("week", new Date(thisWeek.start.getTime() - 3600_000), timezone);
}

export async function buildWeeklySummary(userId: string, now = new Date(), timezone?: string) {
  const tz = timezone ?? (await getUserSettings(userId)).timezone;
  // Previous full ISO week.
  const prev = summaryWeek(now, tz);
  const opts = { from: prev.start, to: prev.end, timezone: tz, now };
  const [totals, providers, { tokens, requests }] = await Promise.all([
    getSpendTotals(userId, opts),
    getSpendByProvider(userId, opts),
    getUsageCounts(userId, opts),
  ]);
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
  return {
    week: prev.key,
    subject: `Tally weekly summary — ${prev.key}: ${usd(totals.realUsd)} real / ${usd(totals.apiEquivUsd)} API-equiv`,
    text: lines.join("\n"),
    tokens,
    totals,
  };
}

// ── Idempotency ──────────────────────────────────────────────────────────────────────────
// One marker per (user, ISO week) in the shared `rate_limits` table (no schema change):
//   key   = sha256("weekly-summary:<user>:<week>")  (rate-limit.ts keys are sha256 of other
//           prefixes, so they can't collide)
//   count = 0 → claimed, send in flight; 1 → sent
//   window_start = claim time while pending; "sent at + 7 days" once sent, so the daily
//           stale-row cleanup (window_start < now - 1 day) keeps it for ~8 days — longer
//           than any retry of the Monday run, after which the week key can never recur.
// A pending claim older than CLAIM_TTL is treated as a crashed run and may be re-claimed;
// a failed send releases the claim so the next run retries.
const CLAIM_TTL_MIN = 10;
const SEND_CONCURRENCY = 4;

const markerKey = (userId: string, week: string) => sha256Hex(`weekly-summary:${userId}:${week}`);

/** True if this run now owns sending `week` to the user (not sent, not in flight elsewhere). */
async function claimWeek(userId: string, week: string): Promise<boolean> {
  const now = Date.now();
  const rows = await queryRows<{ key: string }>(sql`
    INSERT INTO rate_limits AS rl (key, window_start, count)
    VALUES (${markerKey(userId, week)}, ${now}, 0)
    ON CONFLICT (key) DO UPDATE SET window_start = ${now}
      WHERE rl.count = 0 AND rl.window_start < ${now - CLAIM_TTL_MIN * 60_000}
    RETURNING key`);
  return rows.length > 0;
}

async function markSent(userId: string, week: string): Promise<void> {
  await execute(sql`
    UPDATE rate_limits SET count = 1, window_start = ${Date.now() + 7 * 86_400_000}
    WHERE key = ${markerKey(userId, week)}`);
}

async function releaseClaim(userId: string, week: string): Promise<void> {
  await execute(sql`DELETE FROM rate_limits WHERE key = ${markerKey(userId, week)} AND count = 0`);
}

export async function sendWeeklySummaries(
  now = new Date(),
): Promise<{ users: number; sent: number; skipped: number; failed: number }> {
  const users = await queryRows<{ id: string; email: string; timezone: string | null }>(sql`
    SELECT u.id, u.email, s.timezone FROM "user" u JOIN user_settings s ON s.user_id = u.id WHERE s.weekly_summary = 1`);
  let sent = 0;
  let skipped = 0;
  let failed = 0;

  const one = async (u: (typeof users)[number]) => {
    const tz = safeTimeZone(u.timezone);
    const week = summaryWeek(now, tz).key;
    let claimed = false;
    let delivered = false;
    try {
      claimed = await claimWeek(u.id, week);
      if (!claimed) {
        skipped++; // already sent (cron retry / repeated ?weekly=1) or in flight elsewhere
        return;
      }
      const s = await buildWeeklySummary(u.id, now, tz);
      const r = await sendEmail({ to: u.email, subject: s.subject, text: s.text });
      if (!r.ok) throw new Error(r.error ?? "send failed");
      delivered = true;
      sent++;
      await markSent(u.id, week);
    } catch (e) {
      console.error("[summary] failed for user", u.id, e instanceof Error ? e.message : e);
      if (delivered) return; // sent but not marked: the pending claim still blocks re-sends for CLAIM_TTL
      failed++;
      if (claimed) await releaseClaim(u.id, week).catch(() => {});
    }
  };

  // Bounded concurrency: SEND_CONCURRENCY workers pull from a shared queue.
  let next = 0;
  await Promise.all(
    Array.from({ length: Math.min(SEND_CONCURRENCY, users.length) }, async () => {
      while (next < users.length) await one(users[next++]!);
    }),
  );
  return { users: users.length, sent, skipped, failed };
}
