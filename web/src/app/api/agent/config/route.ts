import { authenticateDevice } from "@/lib/server/agent-auth";
import { getPricing } from "@/lib/server/pricing";
import { requestOrigin } from "@/lib/server/url";

export async function GET(req: Request) {
  const a = await authenticateDevice(req);
  if (!a.ok) return a.response;
  const pricing = await getPricing(requestOrigin(req) ?? undefined);
  const interval = Number(process.env.TALLY_SYNC_INTERVAL_SECONDS);
  return Response.json(
    {
      sync_interval_seconds: Number.isFinite(interval) && interval >= 60 ? Math.floor(interval) : 300,
      min_agent_version: process.env.TALLY_MIN_AGENT_VERSION || "0.1.0",
      pricing_version: pricing?.version ?? "",
      device_id: a.device.id,
    },
    { headers: { "Cache-Control": "no-store" } },
  );
}
