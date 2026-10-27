import { startDeviceCode, DEVICE_POLL_INTERVAL_SECONDS } from "@/lib/server/device-flow";
import { bodyErrorResponse, clientIp, readJsonBody, requestGeo } from "@/lib/server/http";
import { rateLimit, rateLimitResponse } from "@/lib/server/rate-limit";
import { getAppUrl } from "@/lib/server/url";

export async function POST(req: Request) {
  const rl = await rateLimit(`device-start:${clientIp(req)}`, 20, 60_000);
  if (!rl.ok) return rateLimitResponse(rl.retryAfter);
  let body: Record<string, unknown> = {};
  try {
    const b = await readJsonBody(req, 8 * 1024);
    if (b && typeof b === "object") body = b as Record<string, unknown>;
  } catch (e) {
    // An empty body is fine here (all fields optional).
    if (!(e instanceof Error && e.message === "empty body")) return bodyErrorResponse(e);
  }
  const { deviceCode, userCode, expiresIn } = await startDeviceCode(body, requestGeo(req.headers));
  const base = getAppUrl(req);
  return Response.json({
    device_code: deviceCode,
    user_code: userCode,
    verification_uri: `${base}/device`,
    verification_uri_complete: `${base}/device?code=${userCode}`,
    expires_in: expiresIn,
    interval: DEVICE_POLL_INTERVAL_SECONDS,
  }, { headers: { "Cache-Control": "private, no-store" } });
}
