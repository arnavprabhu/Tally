#!/usr/bin/env node
// Backfill cost_usd for historical rows that were recorded before a model had a price.
//
//   node scripts/backfill-pricing.mjs --dry-run
//   node scripts/backfill-pricing.mjs
//
// Only rows with cost_usd = 0 and tokens > 0 are touched, and only when the
// pricing table knows the model. Each row is priced at the rate in effect in its
// own hour (the table's "history"), exactly as the agent does (pricing.CostAt), so
// running this after a price change can't apply the new price to old usage.
// Non-zero historical costs are never rewritten.
import { config } from "dotenv";
import { Pool } from "pg";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { costOf, makePricer } from "../src/lib/list-price.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
config({ path: path.join(here, "..", ".env.local"), quiet: true });

const dryRun = process.argv.includes("--dry-run");
if (!process.env.DATABASE_URL) {
  console.error("DATABASE_URL missing (web/.env.local)");
  process.exit(1);
}

const table = JSON.parse(
  fs.readFileSync(path.join(here, "..", "..", "agent", "internal", "pricing", "pricing.json"), "utf8"),
);
const priceFor = makePricer(table);

const pool = new Pool({
  connectionString: process.env.DATABASE_URL,
  ssl: /(^|@)(localhost|127\.0\.0\.1|\[::1\])(:|\/)/.test(process.env.DATABASE_URL) ? false : undefined,
});

const client = await pool.connect();
try {
  await client.query("BEGIN");
  const { rows } = await client.query(`
    SELECT device_id, provider, account_key, model, project, hour, source,
           input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens
    FROM usage_hourly
    WHERE cost_usd = 0
      AND input_tokens + output_tokens + cache_read_tokens + cache_write_tokens + reasoning_tokens > 0
  `);

  const updates = [];
  const byModel = new Map();
  for (const r of rows) {
    const p = priceFor(r.provider, r.model, r.hour);
    if (!p) continue;
    const cost = Math.round(costOf(p, r) * 1e6) / 1e6;
    if (cost <= 0) continue;
    updates.push({ r, cost });
    const e = byModel.get(r.model) ?? { rows: 0, cost: 0 };
    e.rows++;
    e.cost += cost;
    byModel.set(r.model, e);
  }

  console.log(`pricing table ${table.version}; zero-cost rows scanned: ${rows.length}; backfillable: ${updates.length}`);
  for (const [model, e] of [...byModel].sort((a, b) => b[1].cost - a[1].cost)) {
    console.log(`  ${model}: ${e.rows} rows → $${e.cost.toFixed(6)}`);
  }

  if (dryRun) {
    await client.query("ROLLBACK");
    console.log("dry run: nothing written");
    process.exit(0);
  }

  for (const { r, cost } of updates) {
    await client.query(
      // The row's free share (free_tokens, from ingest) takes the same part of the new cost.
      `UPDATE usage_hourly SET cost_usd = $1,
         free_cost_usd = round($1 * free_tokens::numeric / NULLIF(input_tokens + output_tokens + cache_read_tokens
           + cache_write_tokens + reasoning_tokens, 0), 6)
       WHERE device_id = $2 AND provider = $3 AND account_key = $4 AND model = $5
         AND project = $6 AND hour = $7 AND source = $8`,
      [cost, r.device_id, r.provider, r.account_key, r.model, r.project, r.hour, r.source],
    );
  }
  await client.query("COMMIT");
  console.log(`updated ${updates.length} rows`);
} catch (e) {
  await client.query("ROLLBACK").catch(() => {});
  console.error("failed:", e instanceof Error ? e.message : e);
  process.exitCode = 1;
} finally {
  client.release();
  await pool.end();
}
