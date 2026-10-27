import { pollDeviceCode } from "@/lib/server/device-flow";
import { bodyErrorResponse, clientIp, jsonError, readJsonBody } from "@/lib/server/http";
import { rateLimit, rateLimitResponse } from "@/lib/server/rate-limit";

export async function POST(req: Request) {
  let body: unknown;
  try {
    body = await readJsonBody(req, 4 * 1024);
  } catch (e) {
    return bodyErrorResponse(e);
  }
  const deviceCode = (body as { device_code?: unknown })?.device_code;
  if (typeof deviceCode !== "string" || !deviceCode) return jsonError(400, "invalid_device_code");
  // Per-code limit stays in memory (unknown codes are free to mint, so no DB row per code);
  // the per-IP limit is shared across instances.
  const rl = await rateLimit(`device-poll:${deviceCode}`, 40, 60_000, { shared: false });
  if (!rl.ok) return rateLimitResponse(rl.retryAfter);
  const rlIp = await rateLimit(`device-poll-ip:${clientIp(req)}`, 120, 60_000);
  if (!rlIp.ok) return rateLimitResponse(rlIp.retryAfter);
  const r = await pollDeviceCode(deviceCode);
  if (r.status === 200) {
    return Response.json(
      { token: r.token, device_id: r.deviceId, user: r.user },
      { headers: { "Cache-Control": "no-store" } },
    );
  }
  return jsonError(r.status, r.error);
}
