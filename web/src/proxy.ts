import { NextResponse, type NextRequest } from "next/server";
import { getSessionCookie } from "better-auth/cookies";

// Optimistic gate: bounce visitors without a session cookie to /login?next=….
// Real authorization happens server-side in every page/action (requireUser()).
export function proxy(request: NextRequest) {
  const { pathname, search } = request.nextUrl;
  const next = pathname + search;
  const cookie = getSessionCookie(request);
  if (!cookie) {
    const url = request.nextUrl.clone();
    url.pathname = "/login";
    url.search = `?next=${encodeURIComponent(next)}`;
    const res = NextResponse.redirect(url);
    res.headers.set("Cache-Control", "private, no-store");
    return res;
  }
  const headers = new Headers(request.headers);
  headers.set("x-pathname", next);
  return NextResponse.next({ request: { headers } });
}

export const config = {
  matcher: ["/dashboard", "/dashboard/:path*", "/device"],
};
