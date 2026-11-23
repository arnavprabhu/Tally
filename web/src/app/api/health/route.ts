import { sql } from "drizzle-orm";
import { connection } from "next/server";
import { db } from "@/db";

export async function GET() {
  await connection();
  let ok = false;
  try {
    await db.execute(sql`SELECT 1`);
    ok = true;
  } catch (e) {
    console.error("[health] db check failed", e instanceof Error ? e.message : e);
  }
  return Response.json({ ok, db: ok }, { status: ok ? 200 : 503, headers: { "Cache-Control": "no-store" } });
}
