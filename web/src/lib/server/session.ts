import { headers } from "next/headers";
import { redirect } from "next/navigation";
import { auth } from "@/lib/auth";
import { safeNext } from "@/lib/safe-next";

export type SessionUser = {
  id: string;
  email: string;
  name: string;
  image?: string | null;
  plan: string;
  /** When the current session was created (i.e. the last real sign-in). Used for step-up checks. */
  sessionCreatedAt?: Date;
};

/** Current signed-in user (Better Auth session cookie) or null. */
export async function getSessionUser(): Promise<SessionUser | null> {
  const h = await headers();
  let session: Awaited<ReturnType<typeof auth.api.getSession>> = null;
  try {
    session = await auth.api.getSession({ headers: h });
  } catch (e) {
    console.error("[session] getSession failed", e instanceof Error ? e.message : e);
    return null;
  }
  if (!session?.user) return null;
  const u = session.user as typeof session.user & { plan?: string | null };
  return {
    id: u.id,
    email: u.email,
    name: u.name,
    image: u.image ?? null,
    plan: u.plan ?? "free",
    sessionCreatedAt: session.session?.createdAt ? new Date(session.session.createdAt) : undefined,
  };
}

/**
 * Like getSessionUser but redirects to /login?next=… when signed out.
 * Pass `next` (the current path incl. query) when known; otherwise we try the
 * `x-pathname` / `x-url` headers (set by proxy.ts if present), else /dashboard.
 */
export async function requireUser(next?: string): Promise<SessionUser> {
  const u = await getSessionUser();
  if (u) return u;
  let target = next;
  if (!target) {
    const h = await headers();
    target = h.get("x-pathname") ?? h.get("x-url") ?? "/dashboard";
  }
  redirect(`/login?next=${encodeURIComponent(safeNext(target))}`);
}
