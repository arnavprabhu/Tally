"use server";

import { and, eq, isNull } from "drizzle-orm";
import { revalidatePath } from "next/cache";
import { db } from "@/db";
import { devices } from "@/db/schema";
import { requireUser } from "@/lib/server/session";

const UUID = /^[0-9a-f-]{36}$/i;

export async function renameDevice(fd: FormData) {
  const user = await requireUser("/dashboard/machines");
  const id = String(fd.get("id") ?? "");
  const name = String(fd.get("name") ?? "")
    .trim()
    .slice(0, 64);
  if (!UUID.test(id) || !name) return;
  await db
    .update(devices)
    .set({ name })
    .where(and(eq(devices.id, id), eq(devices.userId, user.id)));
  revalidatePath("/dashboard/machines");
}

export async function revokeDevice(fd: FormData) {
  const user = await requireUser("/dashboard/machines");
  const id = String(fd.get("id") ?? "");
  if (!UUID.test(id)) return;
  await db
    .update(devices)
    .set({ revokedAt: new Date() })
    .where(and(eq(devices.id, id), eq(devices.userId, user.id), isNull(devices.revokedAt)));
  revalidatePath("/dashboard/machines");
}

/** Permanently delete a revoked machine and all of its usage rows. */
export async function deleteDevice(fd: FormData) {
  const user = await requireUser("/dashboard/machines");
  const id = String(fd.get("id") ?? "");
  if (!UUID.test(id)) return;
  const rows = await db
    .select({ revokedAt: devices.revokedAt })
    .from(devices)
    .where(and(eq(devices.id, id), eq(devices.userId, user.id)));
  if (!rows[0]?.revokedAt) return; // must revoke first
  await db.delete(devices).where(and(eq(devices.id, id), eq(devices.userId, user.id)));
  revalidatePath("/dashboard/machines");
}
