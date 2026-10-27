// Resolve the public base URL of this app (no trailing slash).

const LOOPBACK_ORIGIN = /^https?:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?$/;

/** Normalizes to scheme://host[:port] (no path, credentials or odd characters), or null. */
function cleanOrigin(u: string): string | null {
  try {
    const url = new URL(u);
    if (url.protocol !== "https:" && url.protocol !== "http:") return null;
    if (url.username || url.password) return null;
    return `${url.protocol}//${url.host}`;
  } catch {
    return null;
  }
}

export function requestOrigin(req?: Request | null): string | null {
  if (!req) return null;
  const h = req.headers;
  const host = h.get("x-forwarded-host") ?? h.get("host");
  if (host) {
    const proto =
      h.get("x-forwarded-proto")?.split(",")[0]?.trim() ??
      (/^(localhost|127\.0\.0\.1|\[::1\])(:\d+)?$/.test(host) ? "http" : "https");
    return cleanOrigin(`${proto}://${host}`);
  }
  try {
    return cleanOrigin(new URL(req.url).origin);
  } catch {
    return null;
  }
}

/** The configured canonical URL: NEXT_PUBLIC_APP_URL / BETTER_AUTH_URL, else Vercel's production domain. */
export function configuredAppUrl(): string | null {
  const env = process.env.NEXT_PUBLIC_APP_URL || process.env.BETTER_AUTH_URL;
  if (env) return cleanOrigin(env.trim());
  // Preview deployments: the platform-set URL of this deployment (not request-derived).
  const preview = process.env.VERCEL_BRANCH_URL || process.env.VERCEL_URL;
  if (process.env.VERCEL_ENV === "preview" && preview) return cleanOrigin(`https://${preview}`);
  if (process.env.VERCEL_PROJECT_PRODUCTION_URL) {
    return cleanOrigin(`https://${process.env.VERCEL_PROJECT_PRODUCTION_URL}`);
  }
  return null;
}

/**
 * The configured canonical URL wins. The request's own Host is only used for a
 * loopback request (local dev / `next start`) or, outside production, when nothing is
 * configured — never to mint URLs for the installer or device login in production,
 * where a spoofed Host header would otherwise end up in `curl … | sh` scripts.
 */
export function getAppUrl(req?: Request | null): string {
  const origin = requestOrigin(req);
  const configured = configuredAppUrl();
  if (origin && LOOPBACK_ORIGIN.test(origin) && (process.env.NODE_ENV !== "production" || !configured)) {
    return origin;
  }
  if (configured) return configured;
  if (process.env.NODE_ENV === "production") {
    throw new Error("NEXT_PUBLIC_APP_URL is not configured");
  }
  return origin ?? "http://localhost:3000";
}
