// Small HTTP helpers shared by route handlers.

export function jsonError(status: number, error: string, extra?: Record<string, unknown>, headers?: HeadersInit) {
  return Response.json({ error, ...extra }, { status, headers });
}

export class BodyError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

/** Read and JSON-parse a request body with a hard size cap. Throws BodyError. */
export async function readJsonBody(req: Request, maxBytes: number): Promise<unknown> {
  const len = Number(req.headers.get("content-length") ?? "0");
  if (len > maxBytes) throw new BodyError(413, "payload too large");
  const buf = await req.arrayBuffer();
  if (buf.byteLength > maxBytes) throw new BodyError(413, "payload too large");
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
 */
export function clientIp(req: Request): string {
  const h = req.headers;
  const direct = h.get("x-real-ip") ?? h.get("x-vercel-forwarded-for")?.split(",")[0];
  if (direct?.trim()) return direct.trim();
  const hops = (h.get("x-forwarded-for") ?? "").split(",").map((s) => s.trim()).filter(Boolean);
  return hops[hops.length - 1] ?? "unknown";
}
