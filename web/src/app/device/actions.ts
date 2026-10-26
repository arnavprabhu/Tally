"use server";

import { redirect } from "next/navigation";
import { requireUser } from "@/lib/server/session";
import { approveDeviceCode, denyDeviceCode } from "@/lib/server/device-flow";

function code(fd: FormData) {
  return String(fd.get("code") ?? "")
    .trim()
    .toUpperCase()
    .slice(0, 16);
}

export async function approveAction(fd: FormData) {
  const c = code(fd);
  const user = await requireUser(`/device?code=${encodeURIComponent(c)}`);
  const r = await approveDeviceCode(user.id, c);
  const q = new URLSearchParams({ code: c });
  if (r.ok) q.set("done", "approved");
  else q.set("error", r.error);
  redirect(`/device?${q}`);
}

export async function denyAction(fd: FormData) {
  const c = code(fd);
  const user = await requireUser(`/device?code=${encodeURIComponent(c)}`);
  const r = await denyDeviceCode(user.id, c);
  const q = new URLSearchParams({ code: c });
  if (r.ok) q.set("done", "denied");
  else q.set("error", r.error);
  redirect(`/device?${q}`);
}
