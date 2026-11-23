// Local D1 for Node tests/scripts: an in-memory Miniflare D1 with migrations/ applied, exposed
// as env.DB through the `cloudflare:workers` stub (run with `--import ./scripts/cf-stub/register.mjs`).
import { readdirSync, readFileSync } from "node:fs";
import { Miniflare } from "miniflare";

export async function startLocalD1(): Promise<{ db: D1Database; dispose: () => Promise<void> }> {
  const mf = new Miniflare({
    modules: true,
    script: "export default {}",
    d1Databases: ["DB"],
  });
  const db = (await mf.getD1Database("DB")) as unknown as D1Database;
  const dir = new URL("../migrations/", import.meta.url);
  for (const f of readdirSync(dir).filter((f) => f.endsWith(".sql")).sort()) {
    const stmts = readFileSync(new URL(f, dir), "utf8")
      .split("--> statement-breakpoint")
      .map((s) => s.trim())
      .filter(Boolean);
    await db.batch(stmts.map((s) => db.prepare(s)));
  }
  ((globalThis as { __CF_ENV__?: Record<string, unknown> }).__CF_ENV__ ??= {}).DB = db;
  return { db, dispose: () => mf.dispose() };
}
