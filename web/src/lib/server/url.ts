// Resolve the public base URL of this app (no trailing slash).

function stripSlash(u: string) {
  return u.replace(/\/+$/, "");
}

export function requestOrigin(req?: Request | null): string | null {
  if (!req) return null;
  const h = req.headers;
  const host = h.get("x-forwarded-host") ?? h.get("host");
  if (host) {
    const proto =
      h.get("x-forwarded-proto")?.split(",")[0]?.trim() ??
      (/^(localhost|127\.0\.0\.1|\[::1\])(:\d+)?$/.test(host) ? "http" : "https");
    return `${proto}://${host}`;
  }
  try {
    return new URL(req.url).origin;
  } catch {
    return null;
  }
}

/**
 * NEXT_PUBLIC_APP_URL wins (stable canonical URL), except when the request
 * comes in on localhost (dev), where the request origin is used.
 */
export function getAppUrl(req?: Request | null): string {
  const origin = requestOrigin(req);
  if (origin && /^https?:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?$/.test(origin)) return origin;
  const env = process.env.NEXT_PUBLIC_APP_URL || process.env.BETTER_AUTH_URL;
  if (env) return stripSlash(env);
  if (origin) return origin;
  if (process.env.VERCEL_PROJECT_PRODUCTION_URL)
    return `https://${process.env.VERCEL_PROJECT_PRODUCTION_URL}`;
  return "http://localhost:3000";
}
