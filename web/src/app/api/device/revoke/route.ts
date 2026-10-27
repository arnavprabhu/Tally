// Agent logout (`tally logout`): POST with `Authorization: Bearer <device token>`,
// no body. Revokes the calling device exactly like the dashboard's revoke
// (sets revoked_at), so the token stops working everywhere.
//   200 {"ok":true}
//   401 {"error":...}  token missing, malformed, invalid or already revoked
//   429 {"error":"rate_limited"}
import { sql } from "drizzle-orm";
import { authenticateDevice } from "@/lib/server/agent-auth";
import { queryRows } from "@/lib/server/db-util";
import { clientIp, jsonError } from "@/lib/server/http";
import { rateLimit, rateLimitResponse } from "@/lib/server/rate-limit";

function noStore(res: Response): Response {
  res.headers.set("Cache-Control", "private, no-store");
  return res;
}

export async function POST(req: Request) {
  const rl = await rateLimit(`device-revoke-ip:${clientIp(req)}`, 30, 60_000);
  if (!rl.ok) return noStore(rateLimitResponse(rl.retryAfter));
  const a = await authenticateDevice(req);
  if (!a.ok) return noStore(a.response);
  const rows = await queryRows(sql`
    UPDATE devices SET revoked_at = now()
    WHERE id = ${a.device.id}::uuid AND user_id = ${a.device.userId} AND revoked_at IS NULL
    RETURNING 1 AS x`);
  // Lost a race with another revoke: the token is no longer valid either way.
  if (!rows.length) return noStore(jsonError(401, "invalid or revoked device token"));
  return Response.json({ ok: true }, { headers: { "Cache-Control": "private, no-store" } });
}
