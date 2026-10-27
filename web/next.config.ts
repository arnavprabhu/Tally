import type { NextConfig } from "next";

// Sent on every response. frame-ancestors/X-Frame-Options stop the /device
// approval page (and everything else) from being framed and clickjacked.
const securityHeaders = [
  { key: "Content-Security-Policy", value: "frame-ancestors 'none'; base-uri 'self'; object-src 'none'" },
  { key: "X-Frame-Options", value: "DENY" },
  { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
  { key: "X-Content-Type-Options", value: "nosniff" },
  { key: "Permissions-Policy", value: "camera=(), microphone=(), geolocation=()" },
  // HTTPS only for two years, subdomains included. Deliberately no `preload`.
  { key: "Strict-Transport-Security", value: "max-age=63072000; includeSubDomains" },
];

// Only the canonical host is indexed: the *.vercel.app alias serves the same pages
// (and must keep serving: agents configured with it send auth headers, which a
// cross-host redirect would drop), so it gets a noindex header instead.
function canonicalHost(): string | null {
  try {
    const host = new URL(process.env.NEXT_PUBLIC_APP_URL ?? "").host;
    return host && !/^(localhost|127\.0\.0\.1)(:\d+)?$/.test(host) ? host : null;
  } catch {
    return null;
  }
}

const nextConfig: NextConfig = {
  async headers() {
    const host = canonicalHost();
    return [
      { source: "/:path*", headers: securityHeaders },
      // Binaries, the installer script and JSON APIs are not search results.
      { source: "/install.sh", headers: [{ key: "X-Robots-Tag", value: "noindex" }] },
      { source: "/downloads/:path*", headers: [{ key: "X-Robots-Tag", value: "noindex" }] },
      { source: "/api/:path*", headers: [{ key: "X-Robots-Tag", value: "noindex" }] },
      ...(host
        ? [
            {
              source: "/:path*",
              missing: [{ type: "host" as const, value: host.replace(/\./g, "\\.") }],
              headers: [{ key: "X-Robots-Tag", value: "noindex" }],
            },
          ]
        : []),
    ];
  },
  cacheComponents: true,
  partialPrefetching: true,
  turbopack: {
    rules: {
      "*.css": {
        loaders: ["@tailwindcss/turbopack"],
        as: "*.css",
      },
    },
  },
};

export default nextConfig;
