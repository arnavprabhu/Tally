// Bearer-token auth for agent (device) API calls.
import { sql } from "drizzle-orm";
import { queryRows } from "./db-util";
import { jsonError } from "./http";
import { looksLikeDeviceToken, sha256Hex } from "./tokens";

export type AuthedDevice = { id: string; userId: string; name: string; hostname: string };

export async function authenticateDevice(
  req: Request,
): Promise<{ ok: true; device: AuthedDevice } | { ok: false; response: Response }> {
  const h = req.headers.get("authorization") ?? "";
  const m = /^Bearer\s+(\S+)$/i.exec(h);
  const token = m?.[1] ?? "";
  if (!token || !looksLikeDeviceToken(token)) {
    return { ok: false, response: jsonError(401, "missing or malformed device token") };
  }
  const rows = await queryRows<{ id: string; user_id: string; name: string; hostname: string }>(sql`
    UPDATE devices SET last_seen_at = now()
    WHERE token_hash = ${sha256Hex(token)} AND revoked_at IS NULL
    RETURNING id, user_id, name, hostname`);
  const d = rows[0];
  if (!d) return { ok: false, response: jsonError(401, "invalid or revoked device token") };
  return { ok: true, device: { id: String(d.id), userId: d.user_id, name: d.name, hostname: d.hostname } };
}
