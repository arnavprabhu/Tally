import { randomUUID } from "node:crypto";
import { sql } from "drizzle-orm";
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
const OWNER_EMAIL = (process.env.TALLY_OWNER_EMAIL || "owner@tally.local").trim().toLowerCase();

let cached: SessionUser | null = null;

/** The owner account. There is no sign-in; the first lookup is cached per process. */
export async function getSessionUser(): Promise<SessionUser> {
  if (cached) return cached;
  const find = () =>
    db
      .select({
        id: userTable.id,
        email: userTable.email,
        name: userTable.name,
        image: userTable.image,
        plan: userTable.plan,
      })
      .from(userTable)
      .where(sql`lower(${userTable.email}) = ${OWNER_EMAIL}`)
      .limit(1);
  let [u] = await find();
  if (!u) {
    // First run on an empty database: create the owner. A database that already has
    // accounts but not this one is a misconfiguration, never a reason to add another.
    const [{ n }] = await db.select({ n: sql<number>`count(*)::int` }).from(userTable);
    if (n > 0) {
      throw new Error(
        `Tally owner ${OWNER_EMAIL} not found, but the database has other accounts. Set TALLY_OWNER_EMAIL to the owner's email.`,
      );
    }
    await db
      .insert(userTable)
      .values({ id: randomUUID(), name: OWNER_EMAIL.split("@")[0] || "owner", email: OWNER_EMAIL, emailVerified: true })
      .onConflictDoNothing();
    [u] = await find();
    if (!u) throw new Error(`Tally owner ${OWNER_EMAIL} could not be created.`);
  }
  cached = { ...u, image: u.image ?? null };
  return cached;
}

/** Kept for call sites that used to redirect to /login; now always returns the owner. */
export async function requireUser(next?: string): Promise<SessionUser> {
  void next;
  return getSessionUser();
}
