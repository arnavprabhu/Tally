import { connection } from "next/server";
import { getSessionUser, requireUser, type SessionUser } from "@/lib/server/session";

// Session reads for Server Components. `connection()` first marks the render as
// request-time so Better Auth's internal `new Date()` never runs during prerender.

export async function pageUser(next: string): Promise<SessionUser> {
  await connection();
  return requireUser(next);
}

export async function maybeUser(): Promise<SessionUser | null> {
  await connection();
  return getSessionUser();
}
