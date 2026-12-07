import { eq } from "drizzle-orm";
import { db } from "@/db";
import { user as userTable } from "@/db/schema";

export type SessionUser = {
  id: string;
  email: string;
  name: string;
  image?: string | null;
  plan: string;
};

/** Single-user install: every request acts as this account. */
const OWNER_EMAIL = process.env.TALLY_OWNER_EMAIL || "owner@example.com";

let cached: SessionUser | null = null;

/** The owner account. There is no sign-in; the first lookup is cached per process. */
export async function getSessionUser(): Promise<SessionUser> {
  if (cached) return cached;
  const [u] = await db
    .select({
      id: userTable.id,
      email: userTable.email,
      name: userTable.name,
      image: userTable.image,
      plan: userTable.plan,
    })
    .from(userTable)
    .where(eq(userTable.email, OWNER_EMAIL))
    .limit(1);
  if (!u) {
    throw new Error(
      `Tally owner ${OWNER_EMAIL} not found. Restore the database or set TALLY_OWNER_EMAIL.`,
    );
  }
  cached = { ...u, image: u.image ?? null };
  return cached;
}

/** Kept for call sites that used to redirect to /login; now always returns the owner. */
export async function requireUser(next?: string): Promise<SessionUser> {
  void next;
  return getSessionUser();
}
