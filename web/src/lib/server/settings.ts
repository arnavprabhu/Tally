import { sql } from "drizzle-orm";
import { bool, queryRows } from "./db-util";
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
    email_alerts: number;
    push_alerts: number;
    weekly_summary: number;
    currency: string;
  }>(sql`SELECT timezone, email_alerts, push_alerts, weekly_summary, currency FROM user_settings WHERE user_id = ${userId}`);
  const r = rows[0];
  if (!r) return { ...DEFAULT_SETTINGS };
  return {
    timezone: safeTimeZone(r.timezone),
    emailAlerts: bool(r.email_alerts),
    pushAlerts: bool(r.push_alerts),
    weeklySummary: bool(r.weekly_summary),
    currency: r.currency || "USD",
  };
}
