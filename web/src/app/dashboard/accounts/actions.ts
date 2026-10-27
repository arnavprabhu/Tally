"use server";

import { and, eq } from "drizzle-orm";
import { revalidatePath } from "next/cache";
import { db } from "@/db";
import { providerAccounts } from "@/db/schema";
import { requireUser } from "@/lib/server/session";

const UUID = /^[0-9a-f-]{36}$/i;
const MODES = new Set(["subscription", "api", "free", "unknown"]);

/** Fields the agent also reports; user_edited pins all of them against agent updates. */
type Editable = { label: string; planName: string | null; billingMode: string; planMonthlyUsd: number | null };
const EDITABLE: (keyof Editable)[] = ["label", "planName", "billingMode", "planMonthlyUsd"];

/** Parse the editable fields (prefix "orig_" reads the values the form was rendered with). */
function readEditable(fd: FormData, prefix = ""): Editable {
  const label = String(fd.get(`${prefix}label`) ?? "")
    .trim()
    .slice(0, 120);
  const planName =
    String(fd.get(`${prefix}plan_name`) ?? "")
      .trim()
      .slice(0, 80) || null;
  const modeRaw = String(fd.get(`${prefix}billing_mode`) ?? "unknown");
  const billingMode = MODES.has(modeRaw) ? modeRaw : "unknown";
  const priceRaw = String(fd.get(`${prefix}plan_monthly_usd`) ?? "").trim();
  let planMonthlyUsd: number | null = null;
  if (priceRaw !== "") {
    const n = Number(priceRaw);
    if (Number.isFinite(n) && n >= 0 && n < 1_000_000) planMonthlyUsd = Math.round(n * 100) / 100;
  }
  return { label, planName, billingMode, planMonthlyUsd };
}

export async function saveAccount(fd: FormData) {
  const user = await requireUser("/dashboard/accounts");
  const id = String(fd.get("id") ?? "");
  if (!UUID.test(id)) return;
  const [current] = await db
    .select({
      label: providerAccounts.label,
      planName: providerAccounts.planName,
      billingMode: providerAccounts.billingMode,
      planMonthlyUsd: providerAccounts.planMonthlyUsd,
      hidden: providerAccounts.hidden,
    })
    .from(providerAccounts)
    .where(and(eq(providerAccounts.id, id), eq(providerAccounts.userId, user.id)));
  if (!current) return;
  const submitted = readEditable(fd);
  // Values the form was rendered with (absent on forms rendered before this field existed).
  const orig = fd.has("orig_label") ? readEditable(fd, "orig_") : null;
  const cur: Editable = {
    label: current.label,
    planName: current.planName,
    billingMode: current.billingMode,
    planMonthlyUsd: current.planMonthlyUsd == null ? null : Number(current.planMonthlyUsd),
  };
  // Only fields the user actually changed: different from the stored value and (when known)
  // from what the form showed. Untouched fields keep whatever the agent reported since the
  // page loaded, and a save that changes nothing agent-managed doesn't pin the account.
  const changes: Partial<Editable> = {};
  for (const k of EDITABLE) {
    if (submitted[k] !== cur[k] && (!orig || submitted[k] !== orig[k])) Object.assign(changes, { [k]: submitted[k] });
  }
  const hidden = fd.get("hidden") === "on";
  const edited = Object.keys(changes).length > 0;
  if (!edited && hidden === current.hidden) return;
  await db
    .update(providerAccounts)
    .set({
      ...changes,
      ...(hidden !== current.hidden ? { hidden } : {}),
      ...(edited ? { userEdited: true } : {}),
      updatedAt: new Date(),
    })
    .where(and(eq(providerAccounts.id, id), eq(providerAccounts.userId, user.id)));
  revalidatePath("/dashboard/accounts");
  revalidatePath("/dashboard");
}

export async function toggleHidden(fd: FormData) {
  const user = await requireUser("/dashboard/accounts");
  const id = String(fd.get("id") ?? "");
  if (!UUID.test(id)) return;
  const hidden = fd.get("hidden") === "1";
  // Hiding is dashboard-only state the agent never reports, so it doesn't set user_edited
  // (which would freeze the agent-reported label/plan/billing fields).
  await db
    .update(providerAccounts)
    .set({ hidden, updatedAt: new Date() })
    .where(and(eq(providerAccounts.id, id), eq(providerAccounts.userId, user.id)));
  revalidatePath("/dashboard/accounts");
  revalidatePath("/dashboard");
}
