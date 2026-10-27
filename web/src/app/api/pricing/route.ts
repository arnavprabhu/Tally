import { getPricing } from "@/lib/server/pricing";

export async function GET() {
  const p = await getPricing();
  return new Response(p?.text ?? "{}", {
    headers: {
      "Content-Type": "application/json; charset=utf-8",
      "Cache-Control": "public, max-age=3600, s-maxage=3600, stale-while-revalidate=86400",
      ...(p ? { ETag: `"${p.version}"` } : {}),
    },
  });
}
