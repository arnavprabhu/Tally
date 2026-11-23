// Bearer-token auth for agent (device) API calls.
import { sql } from "drizzle-orm";
import { queryRows } from "./db-util";
import { clientIp, jsonError } from "./http";
import { peekLimited, rateLimit, rateLimitResponse } from "./rate-limit";
import { looksLikeDeviceToken, sha256Hex } from "./tokens";

export type AuthedDevice = { id: string; userId: string; name: string; hostname: string };

/** Failed token lookups allowed per IP per minute before we stop querying the DB for that IP. */
const AUTH_FAIL_LIMIT = 20;
const AUTH_FAIL_WINDOW_MS = 60_000;

export async function authenticateDevice(
  req: Request,
): Promise<{ ok: true; device: AuthedDevice } | { ok: false; response: Response }> {
  const h = req.headers.get("authorization") ?? "";
  const m = /^Bearer\s+(\S+)$/i.exec(h);
  const token = m?.[1] ?? "";
  if (!token || !looksLikeDeviceToken(token)) {
    return { ok: false, response: jsonError(401, "missing or malformed device token") };
  }
  // Throttle in front of the DB: an IP that keeps presenting bad tokens is
  // rejected from memory before any devices query. Only failures count, so a
  // NAT full of healthy agents is never limited. The failure counter is shared
  // across instances (each failure re-syncs this instance's local copy).
  const failKey = `agent-auth-fail:${clientIp(req)}`;
  const blocked = peekLimited(failKey, AUTH_FAIL_LIMIT);
  if (!blocked.ok) return { ok: false, response: rateLimitResponse(blocked.retryAfter) };

  const rows = await queryRows<{ id: string; user_id: string; name: string; hostname: string }>(sql`
    UPDATE devices SET last_seen_at = ${Date.now()}
    WHERE token_hash = ${sha256Hex(token)} AND revoked_at IS NULL
    RETURNING id, user_id, name, hostname`);
  const d = rows[0];
  if (!d) {
    const rl = await rateLimit(failKey, AUTH_FAIL_LIMIT, AUTH_FAIL_WINDOW_MS);
    if (!rl.ok) return { ok: false, response: rateLimitResponse(rl.retryAfter) };
    return { ok: false, response: jsonError(401, "invalid or revoked device token") };
  }
  return { ok: true, device: { id: String(d.id), userId: d.user_id, name: d.name, hostname: d.hostname } };
}
