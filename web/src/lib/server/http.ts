// Small HTTP helpers shared by route handlers.

/** JSON error for API routes. Never cacheable: errors on credential endpoints must not be stored by any cache. */
export function jsonError(status: number, error: string, extra?: Record<string, unknown>, headers?: HeadersInit) {
  const h = new Headers(headers);
  if (!h.has("Cache-Control")) h.set("Cache-Control", "private, no-store");
  return Response.json({ error, ...extra }, { status, headers: h });
}

export class BodyError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

/**
 * Read a request body with a hard size cap, streaming: a body without (or with
 * a lying) Content-Length is cancelled as soon as it passes `maxBytes`, so we
 * never buffer more than the cap. Throws BodyError(413).
 */
export async function readBodyBytes(req: Request, maxBytes: number): Promise<Uint8Array> {
  const len = Number(req.headers.get("content-length") ?? "0");
  if (Number.isFinite(len) && len > maxBytes) throw new BodyError(413, "payload too large");
  if (!req.body) return new Uint8Array(0);
  const reader = req.body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > maxBytes) {
      await reader.cancel().catch(() => {});
      throw new BodyError(413, "payload too large");
    }
    chunks.push(value);
  }
  if (chunks.length === 1) return chunks[0]!;
  const out = new Uint8Array(total);
  let off = 0;
  for (const c of chunks) {
    out.set(c, off);
    off += c.byteLength;
  }
  return out;
}

/** Read and JSON-parse a request body with a hard size cap. Throws BodyError. */
export async function readJsonBody(req: Request, maxBytes: number): Promise<unknown> {
  const buf = await readBodyBytes(req, maxBytes);
  if (buf.byteLength === 0) throw new BodyError(400, "empty body");
  try {
    return JSON.parse(new TextDecoder().decode(buf));
  } catch {
    throw new BodyError(400, "invalid JSON");
  }
}

export function bodyErrorResponse(e: unknown) {
  if (e instanceof BodyError) return jsonError(e.status, e.message);
  throw e;
}

/**
 * Client IP for rate limiting. Prefer the headers Vercel's edge sets itself
 * (x-real-ip / x-vercel-forwarded-for), then the right-most X-Forwarded-For hop
 * (the one appended by the nearest proxy). Never the left-most hop: a client
 * can put anything there.
 *
 * DEPLOYMENT ASSUMPTION: this is only correct behind Vercel's edge, which
 * overwrites x-real-ip / x-vercel-forwarded-for and appends to X-Forwarded-For.
 * If the app is ever served directly (self-hosted `next start`, another CDN or
 * proxy that passes these headers through), a client can set them itself and
 * pick its own rate-limit key. Re-check this function before changing hosts.
 */
export function clientIp(req: Request): string {
  return clientIpFromHeaders(req.headers);
}

/** clientIp for Server Components / actions, which get `headers()` rather than a Request. */
export function clientIpFromHeaders(h: Headers): string {
  const direct = h.get("x-real-ip") ?? h.get("x-vercel-forwarded-for")?.split(",")[0];
  if (direct?.trim()) return direct.trim();
  const hops = (h.get("x-forwarded-for") ?? "").split(",").map((s) => s.trim()).filter(Boolean);
  return hops[hops.length - 1] ?? "unknown";
}

export type RequestGeo = { country: string; region: string; city: string };

function geoField(v: string | null, max: number): string {
  if (!v) return "";
  let s = v;
  try {
    s = decodeURIComponent(v);
  } catch {
    /* keep raw */
  }
  // Display-only text: drop control characters and cap the length.
  return s.replace(/[\u0000-\u001f\u007f]/g, "").trim().slice(0, max);
}

/**
 * Approximate location of the client from Vercel's edge geolocation headers
 * (empty strings when absent, e.g. local dev). Same deployment assumption as clientIp.
 */
export function requestGeo(h: Headers): RequestGeo {
  return {
    country: geoField(h.get("x-vercel-ip-country"), 8).toUpperCase(),
    region: geoField(h.get("x-vercel-ip-country-region"), 16),
    city: geoField(h.get("x-vercel-ip-city"), 64),
  };
}

/** "Austin, TX, US" — or "" when unknown. */
export function formatGeo(g: Partial<RequestGeo>): string {
  return [g.city, g.region, g.country].filter(Boolean).join(", ");
}
