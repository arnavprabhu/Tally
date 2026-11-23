// Daily maintenance + Monday weekly summaries. Runs from the Worker's Cron Trigger
// (worker/index.ts, 12:00 UTC daily) and from GET /api/cron/daily with CRON_SECRET.
import { sql } from "drizzle-orm";
import { execute } from "./db-util";
import { deleteExpiredDeviceCodes } from "./device-flow";
import { deleteStaleRateLimits } from "./rate-limit";
import { sendWeeklySummaries } from "./summary";

const DAY = 86_400_000;

export async function runDailyCron(now = new Date(), opts: { forceWeekly?: boolean } = {}) {
  const result: Record<string, unknown> = { ok: true, at: now.toISOString() };
  const step = async (name: string, fn: () => Promise<unknown>) => {
    try {
      result[name] = await fn();
    } catch (e) {
      result.ok = false;
      result[name] = { error: e instanceof Error ? e.message : String(e) };
      console.error(`[cron] ${name} failed`, e);
    }
  };
  const t = now.getTime();
  await step("expired_device_codes", deleteExpiredDeviceCodes);
  await step("stale_rate_limits", deleteStaleRateLimits);
  await step("expired_sessions", () => execute(sql`DELETE FROM session WHERE expires_at < ${t}`));
  await step("expired_verifications", () => execute(sql`DELETE FROM verification WHERE expires_at < ${t}`));
  await step("pruned_limit_history", () => execute(sql`DELETE FROM limit_history WHERE captured_at < ${t - 30 * DAY}`));
  await step("pruned_alert_events", () => execute(sql`DELETE FROM alert_events WHERE fired_at < ${t - 400 * DAY}`));
  if (now.getUTCDay() === 1 || opts.forceWeekly) await step("weekly_summary", () => sendWeeklySummaries(now));
  return result;
}
