import { sql } from "drizzle-orm";
import { z } from "zod";
import { queryRows } from "@/lib/server/db-util";
import { bodyErrorResponse, jsonError, readJsonBody } from "@/lib/server/http";
import { isAllowedPushEndpoint } from "@/lib/server/push";
import { rateLimit, rateLimitResponse } from "@/lib/server/rate-limit";
import { getSessionUser } from "@/lib/server/session";

const subSchema = z.object({
  endpoint: z.string().url().max(2048).startsWith("https://"),
  keys: z.object({ p256dh: z.string().min(1).max(512), auth: z.string().min(1).max(256) }),
});

/** Browsers/devices kept per user; subscribing past this evicts the oldest. */
const MAX_SUBSCRIPTIONS_PER_USER = 20;

export async function POST(req: Request) {
  const user = await getSessionUser();
  if (!user) return jsonError(401, "unauthorized");
  const rl = await rateLimit(`push-subscribe:${user.id}`, 20, 60 * 60_000);
  if (!rl.ok) return rateLimitResponse(rl.retryAfter);
  let body: unknown;
  try {
    body = await readJsonBody(req, 8 * 1024);
  } catch (e) {
    return bodyErrorResponse(e);
  }
  const raw = body as { subscription?: unknown };
  const p = subSchema.safeParse(raw && typeof raw === "object" && "subscription" in raw ? raw.subscription : body);
  if (!p.success) return jsonError(400, "invalid push subscription");
  if (!isAllowedPushEndpoint(p.data.endpoint)) return jsonError(400, "unsupported push service");
  const ua = (req.headers.get("user-agent") ?? "").slice(0, 300);
  // Only the owner may refresh an existing endpoint's keys; another account's
  // row is never reassigned (that would let anyone who learns an endpoint
  // hijack it and cut off the owner's notifications).
  const rows = await queryRows(sql`
    INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, user_agent)
    VALUES (${user.id}, ${p.data.endpoint}, ${p.data.keys.p256dh}, ${p.data.keys.auth}, ${ua})
    ON CONFLICT (endpoint) DO UPDATE SET p256dh = excluded.p256dh,
      auth = excluded.auth, user_agent = excluded.user_agent
    WHERE push_subscriptions.user_id = excluded.user_id
    RETURNING 1 AS x`);
  if (!rows.length) return jsonError(409, "endpoint_in_use");
  // Cap per user: keep the newest N (the one just written is always kept).
  await queryRows(sql`
    DELETE FROM push_subscriptions WHERE user_id = ${user.id} AND id IN (
      SELECT id FROM push_subscriptions WHERE user_id = ${user.id}
      ORDER BY (endpoint = ${p.data.endpoint}) DESC, created_at DESC OFFSET ${MAX_SUBSCRIPTIONS_PER_USER}
    ) RETURNING 1 AS x`);
  return Response.json({ ok: true });
}

export async function DELETE(req: Request) {
  const user = await getSessionUser();
  if (!user) return jsonError(401, "unauthorized");
  let endpoint: unknown = new URL(req.url).searchParams.get("endpoint");
  if (!endpoint) {
    try {
      endpoint = ((await readJsonBody(req, 8 * 1024)) as { endpoint?: unknown })?.endpoint;
    } catch (e) {
      return bodyErrorResponse(e);
    }
  }
  if (typeof endpoint !== "string" || !endpoint) return jsonError(400, "endpoint required");
  const rows = await queryRows(sql`
    DELETE FROM push_subscriptions WHERE user_id = ${user.id} AND endpoint = ${endpoint} RETURNING 1 AS x`);
  return Response.json({ ok: true, removed: rows.length });
}
