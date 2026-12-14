import { LEGAL } from "@/lib/legal";
import { getAppUrl } from "@/lib/server/url";

// GET /.well-known/security.txt (RFC 9116). Published only when this install names a
// contact address (NEXT_PUBLIC_TALLY_CONTACT_EMAIL); otherwise there is nothing to say.
export async function GET(req: Request) {
  if (!LEGAL.email) return new Response("Not found\n", { status: 404 });
  let base: string;
  try {
    base = getAppUrl(req);
  } catch {
    return new Response("Not found\n", { status: 404 });
  }
  const expires = new Date(Date.now() + 365 * 86_400_000).toISOString();
  const body = [
    `Contact: mailto:${LEGAL.email}`,
    `Expires: ${expires}`,
    "Preferred-Languages: en",
    `Canonical: ${base}/.well-known/security.txt`,
    `Policy: ${base}/docs#verify`,
    "",
  ].join("\n");
  return new Response(body, { headers: { "Content-Type": "text/plain; charset=utf-8", "Cache-Control": "no-store" } });
}
