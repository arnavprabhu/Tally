import { sql } from "drizzle-orm";
import { queryRows } from "@/lib/server/db-util";
import { countedUsage } from "@/lib/server/usage-rule";

export type DeviceUsage = { device_id: string | null; cost: number | string | null; tokens: number | string | null };

/**
 * Per-device API-equivalent value and tokens for [from, to) with the dashboard's rule
 * (usage-rule.ts): billing_api rows count for account-days without local rows (so
 * billing-only accounts aren't $0), never on top of them, and hidden accounts are excluded.
 * Matches the overview's "By machine" breakdown for the same period.
 */
export async function getDeviceUsage(userId: string, from: Date, to: Date, timezone: string): Promise<DeviceUsage[]> {
  return queryRows<DeviceUsage>(sql`
    SELECT u.device_id AS device_id, sum(u.cost_usd) AS cost,
           sum(u.input_tokens + u.output_tokens + u.cache_read_tokens + u.cache_write_tokens + u.reasoning_tokens) AS tokens
    FROM ${countedUsage(userId, { from, to, timezone })} u
    GROUP BY 1`);
}
