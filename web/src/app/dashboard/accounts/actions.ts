"use server";

import { and, eq } from "drizzle-orm";
import { revalidatePath } from "next/cache";
import { db } from "@/db";
import { providerAccounts } from "@/db/schema";
import { requireUser } from "@/lib/server/session";

const UUID = /^[0-9a-f-]{36}$/i;
const MODES = new Set(["subscription", "api", "free", "unknown"]);

export async function saveAccount(fd: FormData) {
  const user = await requireUser("/dashboard/accounts");
  const id = String(fd.get("id") ?? "");
  if (!UUID.test(id)) return;
  const label = String(fd.get("label") ?? "")
    .trim()
    .slice(0, 120);
  const planName =
    String(fd.get("plan_name") ?? "")
      .trim()
      .slice(0, 80) || null;
  const modeRaw = String(fd.get("billing_mode") ?? "unknown");
  const billingMode = MODES.has(modeRaw) ? modeRaw : "unknown";
  const priceRaw = String(fd.get("plan_monthly_usd") ?? "").trim();
  let planMonthlyUsd: number | null = null;
  if (priceRaw !== "") {
    const n = Number(priceRaw);
    if (Number.isFinite(n) && n >= 0 && n < 1_000_000) planMonthlyUsd = Math.round(n * 100) / 100;
  }
  const hidden = fd.get("hidden") === "on";
  await db
    .update(providerAccounts)
    .set({ label, planName, billingMode, planMonthlyUsd, hidden, userEdited: true, updatedAt: new Date() })
    .where(and(eq(providerAccounts.id, id), eq(providerAccounts.userId, user.id)));
  revalidatePath("/dashboard/accounts");
  revalidatePath("/dashboard");
}

export async function toggleHidden(fd: FormData) {
  const user = await requireUser("/dashboard/accounts");
  const id = String(fd.get("id") ?? "");
  if (!UUID.test(id)) return;
  const hidden = fd.get("hidden") === "1";
  await db
    .update(providerAccounts)
    .set({ hidden, userEdited: true, updatedAt: new Date() })
    .where(and(eq(providerAccounts.id, id), eq(providerAccounts.userId, user.id)));
  revalidatePath("/dashboard/accounts");
  revalidatePath("/dashboard");
}
