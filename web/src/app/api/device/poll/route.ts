import { pollDeviceCode } from "@/lib/server/device-flow";
import { bodyErrorResponse, jsonError, readJsonBody } from "@/lib/server/http";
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
  const rl = rateLimit(`device-poll:${deviceCode}`, 40, 60_000);
  if (!rl.ok) return rateLimitResponse(rl.retryAfter);
  const r = await pollDeviceCode(deviceCode);
  if (r.status === 200) {
    return Response.json(
      { token: r.token, device_id: r.deviceId, user: r.user },
      { headers: { "Cache-Control": "no-store" } },
    );
  }
  return jsonError(r.status, r.error);
}
