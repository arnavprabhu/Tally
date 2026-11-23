import { env } from "cloudflare:workers";
import { drizzle, type DrizzleD1Database } from "drizzle-orm/d1";
import * as schema from "./schema";

export type DB = DrizzleD1Database<typeof schema>;

let cached: { binding: D1Database; db: DB } | null = null;

/** The raw `DB` D1 binding (resolved per call so tests can swap it). */
export function d1(): D1Database {
  const binding = (env as { DB?: D1Database }).DB;
  if (!binding) throw new Error("D1 binding `DB` is not configured");
  return binding;
}

/** Drizzle client over the `DB` D1 binding. */
export function getDb(): DB {
  const binding = d1();
  if (cached?.binding !== binding) cached = { binding, db: drizzle(binding, { schema }) };
  return cached.db;
}

/** `db.select()…` etc. Property access resolves the binding lazily (none at module load). */
export const db: DB = new Proxy({} as DB, {
  get(_t, prop) {
    const real = getDb();
    const v = Reflect.get(real, prop, real);
    return typeof v === "function" ? v.bind(real) : v;
  },
});

export { schema };
