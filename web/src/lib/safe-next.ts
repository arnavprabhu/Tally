// Shared post-login redirect sanitiser (client and server). Every place that
// redirects to a user-supplied `next` must go through this.
//
// Accepts only same-origin relative paths and returns them normalised as
// pathname + search + hash. Rejects anything a URL parser could turn into an
// off-site target: protocol-relative `//host`, backslashes (`/\host`), ASCII
// control chars / whitespace (the WHATWG parser strips tab/newline, so
// `/\t/evil.com` becomes `//evil.com`), and encoded slashes/backslashes right
// after the leading `/` (`/%2fevil.com`, `/%5cevil.com`).

const BASE = "https://app.invalid";

export function safeNext(input: unknown, fallback = "/dashboard"): string {
  const s = Array.isArray(input) ? input[0] : input;
  if (typeof s !== "string" || !s || s.length > 2048) return fallback;
  if (s[0] !== "/" || s.startsWith("//")) return fallback;
  // Backslash, C0 controls, space, DEL and the C1 / Unicode whitespace range.
  if (/[\\\u0000-\u0020\u007f-\u00a0\u1680\u2000-\u200f\u2028\u2029\u202f\u205f\u3000\ufeff]/.test(s)) return fallback;
  if (/^\/+%(2f|5c)/i.test(s)) return fallback;
  let u: URL;
  try {
    u = new URL(s, BASE);
  } catch {
    return fallback;
  }
  if (u.origin !== BASE) return fallback;
  const out = u.pathname + u.search + u.hash;
  // Belt and braces: the normalised result must itself be a plain local path.
  if (!out.startsWith("/") || out.startsWith("//") || /^\/+%(2f|5c)/i.test(out)) return fallback;
  return out;
}
