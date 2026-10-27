"use server";

import { headers } from "next/headers";
import { redirect } from "next/navigation";
import { clientIpFromHeaders } from "@/lib/server/http";
import { requireUser } from "@/lib/server/session";
import { approveDeviceCode, denyDeviceCode } from "@/lib/server/device-flow";
import { rateLimit } from "@/lib/server/rate-limit";

function code(fd: FormData) {
  return String(fd.get("code") ?? "")
    .trim()
    .toUpperCase()
    .slice(0, 16);
}

/**
 * Approve + deny attempts: per user per minute, and per client IP per hour (so one
 * network can't mass-approve across many accounts). Fails closed: approval mints a credential.
 */
async function throttled(userId: string): Promise<boolean> {
  const ip = clientIpFromHeaders(await headers());
  const perIp = await rateLimit(`device-approve-ip:${ip}`, 30, 3600_000, { failClosed: true });
  if (!perIp.ok) return true;
  const rl = await rateLimit(`device-approve:${userId}`, 10, 60_000, { failClosed: true });
  return !rl.ok;
}

export async function approveAction(fd: FormData) {
  const c = code(fd);
  const user = await requireUser(`/device?code=${encodeURIComponent(c)}`);
  if (await throttled(user.id)) redirect(`/device?${new URLSearchParams({ code: c, error: "rate_limited" })}`);
  const r = await approveDeviceCode(user.id, c);
  const q = new URLSearchParams({ code: c });
  if (r.ok) q.set("done", "approved");
  else q.set("error", r.error);
  redirect(`/device?${q}`);
}

export async function denyAction(fd: FormData) {
  const c = code(fd);
  const user = await requireUser(`/device?code=${encodeURIComponent(c)}`);
  if (await throttled(user.id)) redirect(`/device?${new URLSearchParams({ code: c, error: "rate_limited" })}`);
  const r = await denyDeviceCode(user.id, c);
  const q = new URLSearchParams({ code: c });
  if (r.ok) q.set("done", "denied");
  else q.set("error", r.error);
  redirect(`/device?${q}`);
}
