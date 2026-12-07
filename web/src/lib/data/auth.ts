import { connection } from "next/server";
import { getSessionUser, requireUser, type SessionUser } from "@/lib/server/session";

// Owner-account reads for Server Components. `connection()` first marks the render as
// request-time so database reads never run during prerender.

export async function pageUser(next: string): Promise<SessionUser> {
  await connection();
  return requireUser(next);
}

export async function maybeUser(): Promise<SessionUser | null> {
  await connection();
  return getSessionUser();
}
