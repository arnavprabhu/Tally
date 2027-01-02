import { authenticateDevice } from "@/lib/server/agent-auth";
import { evaluateAlertsThrottled } from "@/lib/server/alerts";
import { bodyErrorResponse, jsonError, readJsonBody } from "@/lib/server/http";
import { applyIngest, MAX_INGEST_BYTES, parseIngest } from "@/lib/server/ingest";
import { getPricing } from "@/lib/server/pricing";
import { rateLimit, rateLimitResponse } from "@/lib/server/rate-limit";
import { makePricer } from "@/lib/list-price.mjs";

export async function POST(req: Request) {
  const a = await authenticateDevice(req);
  if (!a.ok) return a.response;
  const { device } = a;

  // Per device, plus per user so many devices on one account can't multiply the budget.
  const rl = await rateLimit(`ingest:${device.id}`, 120, 60_000);
  if (!rl.ok) return rateLimitResponse(rl.retryAfter);
  const rlUser = await rateLimit(`ingest-user:${device.userId}`, 240, 60_000);
  if (!rlUser.ok) return rateLimitResponse(rlUser.retryAfter);

  let body: unknown;
  try {
    body = await readJsonBody(req, MAX_INGEST_BYTES);
  } catch (e) {
    return bodyErrorResponse(e);
  }
  // Rows the agent could not price (a model newer than its table) get the list price
  // from the server's table, as of the row's hour.
  const pricing = await getPricing();
  const parsed = parseIngest(body, new Date(), pricing ? makePricer(pricing.json) : null);
  if (!parsed.ok) return jsonError(400, parsed.error);
  const d = parsed.data;

  try {
    await applyIngest(device.userId, device.id, d);
  } catch (e) {
    const cause = e instanceof Error && e.cause ? e.cause : null;
    console.error("[ingest] db error", e instanceof Error ? e.message : e, cause ? { cause } : "");
    return jsonError(500, "ingest failed");
  }

  if (d.usage.length || d.limits.length) {
    // At most one evaluation per user per minute (shared across instances and devices);
    // throttled requests skip silently and the next evaluation covers their data.
    try {
      await evaluateAlertsThrottled(device.userId);
    } catch (e) {
      console.error("[ingest] alert evaluation failed", e instanceof Error ? e.message : e);
    }
  }

  const rejected = d.rejected.usage + d.rejected.limits + d.rejected.accounts;
  return Response.json({
    ok: true,
    accepted: { usage: d.usage.length, limits: d.limits.length, accounts: d.accounts.length },
    ...(rejected ? { rejected: d.rejected } : {}),
    server_time: new Date().toISOString(),
  });
}
