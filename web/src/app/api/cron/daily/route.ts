import { timingSafeEqual } from "node:crypto";
import { runDailyCron } from "@/lib/server/cron";
import { jsonError } from "@/lib/server/http";

// On Cloudflare the Cron Trigger calls runDailyCron() directly (worker/index.ts). This route
// stays for manual runs: GET with `Authorization: Bearer $CRON_SECRET`.
function authorized(req: Request): boolean {
  const secret = process.env.CRON_SECRET;
  // Without a secret, only local development is open; deployed Workers need CRON_SECRET.
  if (!secret) return process.env.NODE_ENV === "development";
  const got = Buffer.from(req.headers.get("authorization") ?? "");
  const want = Buffer.from(`Bearer ${secret}`);
  return got.length === want.length && timingSafeEqual(got, want);
}

export async function GET(req: Request) {
  if (!authorized(req)) return jsonError(401, "unauthorized");
  const url = new URL(req.url);
  const forceWeekly = process.env.NODE_ENV !== "production" && url.searchParams.get("weekly") === "1";
  const result = await runDailyCron(new Date(), { forceWeekly });
  return Response.json(result, { status: result.ok ? 200 : 500, headers: { "Cache-Control": "no-store" } });
}
