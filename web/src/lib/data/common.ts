import { and, asc, eq } from "drizzle-orm";
import { db } from "@/db";
import { devices, providerAccounts, userSettings } from "@/db/schema";
import { safeTz } from "./period";

export type Settings = {
  timezone: string;
  emailAlerts: boolean;
  pushAlerts: boolean;
  weeklySummary: boolean;
  exists: boolean;
};

export async function getSettings(userId: string): Promise<Settings> {
  const rows = await db.select().from(userSettings).where(eq(userSettings.userId, userId)).limit(1);
  const r = rows[0];
  return {
    timezone: safeTz(r?.timezone),
    emailAlerts: r?.emailAlerts ?? true,
    pushAlerts: r?.pushAlerts ?? true,
    weeklySummary: r?.weeklySummary ?? false,
    exists: Boolean(r),
  };
}

export async function getTimezone(userId: string): Promise<string> {
  return (await getSettings(userId)).timezone;
}

export type DeviceRow = typeof devices.$inferSelect;
export type AccountRow = typeof providerAccounts.$inferSelect;

export async function listDevices(userId: string, includeRevoked = true): Promise<DeviceRow[]> {
  const rows = await db
    .select()
    .from(devices)
    .where(eq(devices.userId, userId))
    .orderBy(asc(devices.createdAt));
  return includeRevoked ? rows : rows.filter((d) => !d.revokedAt);
}

export async function listAccounts(userId: string): Promise<AccountRow[]> {
  return db
    .select()
    .from(providerAccounts)
    .where(eq(providerAccounts.userId, userId))
    .orderBy(asc(providerAccounts.provider), asc(providerAccounts.label));
}

export async function countActiveDevices(userId: string): Promise<number> {
  const rows = await db
    .select({ id: devices.id, revokedAt: devices.revokedAt })
    .from(devices)
    .where(and(eq(devices.userId, userId)));
  return rows.filter((r) => !r.revokedAt).length;
}

export function accountDisplay(a: Pick<AccountRow, "label" | "accountKey" | "provider">): string {
  if (a.label) return a.label;
  if (!a.accountKey) return "default account";
  return `acct ${a.accountKey.slice(0, 8)}`;
}
