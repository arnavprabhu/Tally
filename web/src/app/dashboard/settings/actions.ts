"use server";

import { revalidatePath } from "next/cache";
import { db } from "@/db";
import { userSettings } from "@/db/schema";
import { requireUser } from "@/lib/server/session";
import { isValidTimeZone } from "@/lib/data/period";

export type SettingsState = { ok: boolean; error?: string; at?: number };

export async function saveSettings(_prev: SettingsState, fd: FormData): Promise<SettingsState> {
  const user = await requireUser("/dashboard/settings");
  const timezone = String(fd.get("timezone") ?? "UTC");
  if (!isValidTimeZone(timezone)) return { ok: false, error: "Unknown time zone" };
  const values = {
    timezone,
    emailAlerts: fd.get("email_alerts") === "on",
    pushAlerts: fd.get("push_alerts") === "on",
    weeklySummary: fd.get("weekly_summary") === "on",
  };
  await db
    .insert(userSettings)
    .values({ userId: user.id, ...values })
    .onConflictDoUpdate({ target: userSettings.userId, set: values });
  revalidatePath("/dashboard", "layout");
  return { ok: true, at: Date.now() };
}
