import { after } from "next/server";
import { notifyDeviceLinked, pollDeviceCode } from "@/lib/server/device-flow";
import { bodyErrorResponse, clientIp, jsonError, readJsonBody, requestGeo } from "@/lib/server/http";
import { rateLimit, rateLimitResponse } from "@/lib/server/rate-limit";
import { looksLikeDeviceCode } from "@/lib/server/tokens";

/** Every poll response (errors included) is per-client and must never be cached. */
function noStore(res: Response): Response {
  res.headers.set("Cache-Control", "private, no-store");
  return res;
}

export async function POST(req: Request) {
  let body: unknown;
  try {
    body = await readJsonBody(req, 4 * 1024);
  } catch (e) {
    return noStore(bodyErrorResponse(e));
  }
  const deviceCode = (body as { device_code?: unknown })?.device_code;
  // Reject anything that can't be a real code before it can create any limiter state.
  if (typeof deviceCode !== "string" || !looksLikeDeviceCode(deviceCode)) return noStore(jsonError(400, "invalid_device_code"));
  // Per-IP limit first (shared across instances), so one client can't mint
  // unlimited per-code buckets. The per-code limit stays in memory (unknown
  // codes are free to mint, so no DB row per code).
  const rlIp = await rateLimit(`device-poll-ip:${clientIp(req)}`, 120, 60_000);
  if (!rlIp.ok) return noStore(rateLimitResponse(rlIp.retryAfter));
  const rl = await rateLimit(`device-poll:${deviceCode}`, 40, 60_000, { shared: false });
  if (!rl.ok) return noStore(rateLimitResponse(rl.retryAfter));
  const r = await pollDeviceCode(deviceCode);
  if (r.status === 200) {
    // The token just went to this client: tell the account owner where it linked from.
    const geo = requestGeo(req.headers);
    after(() => notifyDeviceLinked(r.deviceId, geo));
    return Response.json(
      { token: r.token, device_id: r.deviceId, user: r.user },
      { headers: { "Cache-Control": "private, no-store" } },
    );
  }
  return noStore(jsonError(r.status, r.error));
}
