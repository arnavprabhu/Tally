// DEV + STAGING ONLY: approve a device user_code for the signed-in session (smoke tests without a
// browser). Same power as the /device page (session + code); 404 on the production Worker.
import { approveDeviceCode, denyDeviceCode } from "@/lib/server/device-flow";
import { bodyErrorResponse, jsonError, readJsonBody } from "@/lib/server/http";
import { getSessionUser } from "@/lib/server/session";

export async function POST(req: Request) {
  if (process.env.NODE_ENV === "production" && process.env.TALLY_ENV !== "staging") return jsonError(404, "not found");
  const user = await getSessionUser();
  if (!user) return jsonError(401, "unauthorized");
  let body: { user_code?: unknown; deny?: unknown };
  try {
    body = (await readJsonBody(req, 4 * 1024)) as typeof body;
  } catch (e) {
    return bodyErrorResponse(e);
  }
  if (typeof body?.user_code !== "string") return jsonError(400, "user_code required");
  const r = body.deny ? await denyDeviceCode(user.id, body.user_code) : await approveDeviceCode(user.id, body.user_code);
  if (!r.ok) return jsonError(400, r.error);
  return Response.json(r);
}
