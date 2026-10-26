import { getPricing } from "@/lib/server/pricing";
import { requestOrigin } from "@/lib/server/url";

export async function GET(req: Request) {
  const p = await getPricing(requestOrigin(req) ?? undefined);
  return new Response(p?.text ?? "{}", {
    headers: {
      "Content-Type": "application/json; charset=utf-8",
      "Cache-Control": "public, max-age=3600, s-maxage=3600, stale-while-revalidate=86400",
      ...(p ? { ETag: `"${p.version}"` } : {}),
    },
  });
}
