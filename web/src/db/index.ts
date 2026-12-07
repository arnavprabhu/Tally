import { Pool } from "pg";
import { drizzle } from "drizzle-orm/node-postgres";
import type { SQL } from "drizzle-orm";
import * as schema from "./schema";

const url = process.env.DATABASE_URL;
if (!url) throw new Error("DATABASE_URL is not set");

// Local Postgres usually has no TLS; a loopback host gets a plain connection.
function isLoopback(databaseUrl: string): boolean {
  try {
    const host = new URL(databaseUrl).hostname.replace(/^\[|\]$/g, "");
    return host === "localhost" || host === "127.0.0.1" || host === "::1";
  } catch {
    return false;
  }
}

// Keep one pool across Next.js dev hot reloads instead of leaking a pool per reload.
const globalForDb = globalThis as unknown as { __tallyPool?: Pool };
const pool =
  globalForDb.__tallyPool ??
  new Pool({
    connectionString: url,
    ssl: isLoopback(url) ? false : undefined,
  });

if (process.env.NODE_ENV !== "production") globalForDb.__tallyPool = pool;

export const db = drizzle(pool, { schema });

/**
 * Execute a list of statements in one transaction (the node-postgres driver has no
 * `db.batch`). Returns each statement's result in order.
 */
export async function runBatch(statements: SQL[]): Promise<unknown[]> {
  return db.transaction(async (tx) => {
    const results: unknown[] = [];
    for (const statement of statements) {
      results.push(await tx.execute(statement));
    }
    return results;
  });
}

export { schema };
