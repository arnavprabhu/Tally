#!/usr/bin/env node
// Restore the JSON dump taken from the former hosted database into DATABASE_URL.
//
//   node scripts/restore-dump.mjs                 # uses .local-backup/neon-dump
//   node scripts/restore-dump.mjs /path/to/dump
//
// The schema must exist first: pnpm db:migrate. Existing rows are kept
// (ON CONFLICT DO NOTHING), so this is safe to re-run.
import { config } from "dotenv";
import { Pool } from "pg";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
config({ path: path.join(here, "..", ".env.local"), quiet: true });

const dir = process.argv[2] || path.join(here, "..", ".local-backup", "neon-dump");
if (!process.env.DATABASE_URL) {
  console.error("DATABASE_URL missing (web/.env.local)");
  process.exit(1);
}
if (!fs.existsSync(path.join(dir, "_all.json"))) {
  console.error(`no dump at ${dir} (expected _all.json)`);
  process.exit(1);
}

const pool = new Pool({
  connectionString: process.env.DATABASE_URL,
  ssl: /(^|@)(localhost|127\.0\.0\.1|\[::1\])(:|\/)/.test(process.env.DATABASE_URL) ? false : undefined,
});

// Parent tables first so foreign keys are satisfied.
const ORDER = [
  "user",
  "account",
  "session",
  "verification",
  "user_settings",
  "devices",
  "device_codes",
  "provider_accounts",
  "usage_hourly",
  "limit_snapshots",
  "limit_history",
  "alert_rules",
  "alert_events",
  "push_subscriptions",
  "rate_limits",
];

const quote = (id) => `"${id.replace(/"/g, '""')}"`;

for (const table of ORDER) {
  const file = path.join(dir, `${table}.json`);
  if (!fs.existsSync(file)) continue;
  const rows = JSON.parse(fs.readFileSync(file, "utf8"));
  if (!rows.length) {
    console.log(`${table}: 0 rows`);
    continue;
  }
  const cols = Object.keys(rows[0]);
  for (let start = 0; start < rows.length; start += 200) {
    const chunk = rows.slice(start, start + 200);
    const params = [];
    const tuples = chunk.map((row) => {
      const marks = cols.map((c) => {
        params.push(row[c]);
        return `$${params.length}`;
      });
      return `(${marks.join(",")})`;
    });
    await pool.query(
      `INSERT INTO ${quote(table)} (${cols.map(quote).join(",")}) VALUES ${tuples.join(",")} ON CONFLICT DO NOTHING`,
      params,
    );
  }
  console.log(`${table}: ${rows.length} rows`);
}

// Advance serial sequences past restored explicit IDs so subsequent inserts don't collide.
await pool.query(
  `SELECT setval(pg_get_serial_sequence('limit_history', 'id'), COALESCE((SELECT max(id) FROM limit_history), 1), (SELECT EXISTS (SELECT 1 FROM limit_history)))`,
);

await pool.end();
console.log(`restored ${dir}`);
