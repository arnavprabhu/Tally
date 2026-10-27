import { sql } from "drizzle-orm";
import { timingSafeEqual } from "node:crypto";
import { queryRows } from "@/lib/server/db-util";
import { deleteExpiredDeviceCodes } from "@/lib/server/device-flow";
import { jsonError } from "@/lib/server/http";
import { deleteStaleRateLimits } from "@/lib/server/rate-limit";
import { sendWeeklySummaries } from "@/lib/server/summary";

function authorized(req: Request): boolean {
  const secret = process.env.CRON_SECRET;
  // Without a secret, only local `next dev` is open. Vercel previews and
  // production run with NODE_ENV=production and must have CRON_SECRET set.
  if (!secret) return process.env.NODE_ENV === "development";
  const got = Buffer.from(req.headers.get("authorization") ?? "");
  const want = Buffer.from(`Bearer ${secret}`);
  return got.length === want.length && timingSafeEqual(got, want);
}

export async function GET(req: Request) {
  if (!authorized(req)) return jsonError(401, "unauthorized");
  const url = new URL(req.url);
  const now = new Date();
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
  await step("expired_device_codes", deleteExpiredDeviceCodes);
  await step("stale_rate_limits", deleteStaleRateLimits);
  await step("expired_sessions", async () =>
    (await queryRows(sql`DELETE FROM session WHERE expires_at < now() RETURNING 1 AS x`)).length,
  );
  await step("expired_verifications", async () =>
    (await queryRows(sql`DELETE FROM verification WHERE expires_at < now() RETURNING 1 AS x`)).length,
  );
  await step("pruned_limit_history", async () =>
    (await queryRows(sql`DELETE FROM limit_history WHERE captured_at < now() - interval '30 days' RETURNING 1 AS x`)).length,
  );
  await step("pruned_alert_events", async () =>
    (await queryRows(sql`DELETE FROM alert_events WHERE fired_at < now() - interval '400 days' RETURNING 1 AS x`)).length,
  );
  const force = process.env.NODE_ENV !== "production" && url.searchParams.get("weekly") === "1";
  if (now.getUTCDay() === 1 || force) await step("weekly_summary", () => sendWeeklySummaries(now));
  return Response.json(result, { status: result.ok ? 200 : 500 });
}
