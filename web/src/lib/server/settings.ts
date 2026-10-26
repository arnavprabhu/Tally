import { sql } from "drizzle-orm";
import { queryRows } from "./db-util";
import { safeTimeZone } from "./time";

export type UserSettings = {
  timezone: string;
  emailAlerts: boolean;
  pushAlerts: boolean;
  weeklySummary: boolean;
  currency: string;
};

export const DEFAULT_SETTINGS: UserSettings = {
  timezone: "UTC",
  emailAlerts: true,
  pushAlerts: true,
  weeklySummary: false,
  currency: "USD",
};

/** Settings row or defaults (row is optional). */
export async function getUserSettings(userId: string): Promise<UserSettings> {
  const rows = await queryRows<{
    timezone: string;
    email_alerts: boolean;
    push_alerts: boolean;
    weekly_summary: boolean;
    currency: string;
  }>(sql`SELECT timezone, email_alerts, push_alerts, weekly_summary, currency FROM user_settings WHERE user_id = ${userId}`);
  const r = rows[0];
  if (!r) return { ...DEFAULT_SETTINGS };
  return {
    timezone: safeTimeZone(r.timezone),
    emailAlerts: r.email_alerts,
    pushAlerts: r.push_alerts,
    weeklySummary: r.weekly_summary,
    currency: r.currency || "USD",
  };
}
