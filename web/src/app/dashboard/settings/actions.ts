"use server";

import { eq } from "drizzle-orm";
import { cookies } from "next/headers";
import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { db } from "@/db";
import { user as userTable, userSettings } from "@/db/schema";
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

export type DeleteState = { error?: string };

/** Account deletion needs a recent sign-in (same window as Better Auth's default freshAge). */
const DELETE_FRESH_MS = 24 * 60 * 60 * 1000;

export async function deleteAccount(_prev: DeleteState, fd: FormData): Promise<DeleteState> {
  const user = await requireUser("/dashboard/settings");
  const confirm = String(fd.get("confirm") ?? "").trim();
  if (confirm !== "DELETE" && confirm.toLowerCase() !== user.email.toLowerCase()) {
    return { error: "Type DELETE (or your email) to confirm." };
  }
  const signedInAt = user.sessionCreatedAt?.getTime();
  if (!signedInAt || Date.now() - signedInAt > DELETE_FRESH_MS) {
    return { error: "For your security, sign out and sign in again, then delete your account within 24 hours." };
  }
  // Cascades to sessions, devices, usage, limits, alerts, push subscriptions, settings.
  await db.delete(userTable).where(eq(userTable.id, user.id));
  const jar = await cookies();
  for (const c of jar.getAll()) if (c.name.includes("better-auth")) jar.delete(c.name);
  redirect("/?deleted=1");
}
