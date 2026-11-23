import type { NextConfig } from "next";

const isDev = process.env.NODE_ENV === "development";

// Content-Security-Policy. frame-ancestors/X-Frame-Options stop the /device approval
// page (and everything else) from being framed and clickjacked. The fetch directives
// pin every resource and every connection to this origin, so injected markup can't
// load third-party script or beacon data out (connect/img/font/frame/worker 'self').
// script-src still allows inline scripts: Next's per-request nonces need fully dynamic
// rendering, which the statically prerendered (PPR) pages here can't do. That keeps
// this a containment layer, not a full XSS defence; output escaping is the defence.
// No form-action: Chrome applies it to the redirects after an OAuth form post.
const csp = [
  "default-src 'self'",
  `script-src 'self' 'unsafe-inline'${isDev ? " 'unsafe-eval' https://va.vercel-scripts.com" : ""}`,
  "style-src 'self' 'unsafe-inline'",
  "img-src 'self' data: blob:",
  "font-src 'self'",
  `connect-src 'self'${isDev ? " ws: https://va.vercel-scripts.com" : ""}`,
  "worker-src 'self'",
  "manifest-src 'self'",
  "frame-src 'none'",
  "frame-ancestors 'none'",
  "base-uri 'self'",
  "object-src 'none'",
].join("; ");

// Sent on every response.
const securityHeaders = [
  { key: "Content-Security-Policy", value: csp },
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

/** Staging (and any other build whose canonical URL is a *.workers.dev host) is never indexed. */
function isWorkersDevBuild(): boolean {
  try {
    return new URL(process.env.NEXT_PUBLIC_APP_URL ?? "").host.endsWith(".workers.dev");
  } catch {
    return false;
  }
}

const nextConfig: NextConfig = {
  async headers() {
    const host = canonicalHost();
    return [
      { source: "/:path*", headers: securityHeaders },
      ...(isWorkersDevBuild() ? [{ source: "/:path*", headers: [{ key: "X-Robots-Tag", value: "noindex, nofollow" }] }] : []),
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
  async redirects() {
    // /downloads only serves files; send people looking for "the download" to the install docs.
    return [{ source: "/downloads", destination: "/docs#install", permanent: false }];
  },
  // Off on Cloudflare Workers (vinext): pages render per request there, so the PPR static shell
  // this enabled on Vercel has nothing to serve from, and vinext's support is experimental.
  // vinext treats it as ISR and would require a persistent (KV) cache backend. No "use cache"
  // remains in the app (provider docs are bundled at build time instead).
  cacheComponents: false,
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
