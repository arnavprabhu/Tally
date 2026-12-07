#!/usr/bin/env node
// Merge historical usage rows onto canonical model names.
//
//   node scripts/normalize-models.mjs --dry-run   # show what would merge
//   node scripts/normalize-models.mjs             # rewrite usage_hourly
//
// New ingests are canonicalised on the server; this fixes rows recorded before
// that rule existed. Token, request and cost totals are preserved. Rows that
// collapse to the same (device, provider, account, model, project, hour, source)
// key are summed.
import { config } from "dotenv";
import { Pool } from "pg";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { canonicalModel } from "../src/lib/model-name.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
config({ path: path.join(here, "..", ".env.local"), quiet: true });

const dryRun = process.argv.includes("--dry-run");
if (!process.env.DATABASE_URL) {
  console.error("DATABASE_URL missing (web/.env.local)");
  process.exit(1);
}

const pool = new Pool({
  connectionString: process.env.DATABASE_URL,
  ssl: /(^|@)(localhost|127\.0\.0\.1|\[::1\])(:|\/)/.test(process.env.DATABASE_URL) ? false : undefined,
});

const keyOf = (r, model) =>
  [r.device_id, r.provider, r.account_key, model, r.project, r.hour.toISOString(), r.source].join("\u0000");

const client = await pool.connect();
try {
  await client.query("BEGIN");
  const { rows } = await client.query("SELECT * FROM usage_hourly");
  const groups = new Map();

  for (const r of rows) {
    const model = canonicalModel(r.model);
    const key = keyOf(r, model);
    let g = groups.get(key);
    if (!g) {
      g = {
        user_id: r.user_id,
        device_id: r.device_id,
        provider_account_id: r.provider_account_id,
        provider: r.provider,
        account_key: r.account_key,
        model,
        project: r.project,
        hour: r.hour,
        source: r.source,
        input_tokens: 0n,
        output_tokens: 0n,
        cache_read_tokens: 0n,
        cache_write_tokens: 0n,
        reasoning_tokens: 0n,
        requests: 0,
        cost_micros: 0,
        updated_at: r.updated_at,
        rawModels: new Set([r.model]),
      };
      groups.set(key, g);
    } else {
      g.rawModels.add(r.model);
      if (!g.provider_account_id && r.provider_account_id) g.provider_account_id = r.provider_account_id;
      if (r.updated_at > g.updated_at) g.updated_at = r.updated_at;
    }
    g.input_tokens += BigInt(r.input_tokens ?? 0);
    g.output_tokens += BigInt(r.output_tokens ?? 0);
    g.cache_read_tokens += BigInt(r.cache_read_tokens ?? 0);
    g.cache_write_tokens += BigInt(r.cache_write_tokens ?? 0);
    g.reasoning_tokens += BigInt(r.reasoning_tokens ?? 0);
    g.requests += Number(r.requests ?? 0);
    g.cost_micros += Math.round(Number(r.cost_usd ?? 0) * 1e6);
  }

  const mergedModels = new Map();
  for (const g of groups.values()) {
    if (g.rawModels.size > 1) {
      for (const raw of g.rawModels) {
        const entry = mergedModels.get(raw) ?? { canon: g.model, count: 0 };
        entry.count++;
        mergedModels.set(raw, entry);
      }
    }
  }

  console.log(`rows: ${rows.length} → ${groups.size} (${rows.length - groups.size} merged)`);
  if (mergedModels.size) {
    console.log("model aliases:");
    for (const [raw, { canon }] of [...mergedModels].sort()) {
      if (raw !== canon) console.log(`  ${raw}  →  ${canon}`);
    }
  }

  if (dryRun) {
    await client.query("ROLLBACK");
    console.log("dry run: nothing written");
    process.exit(0);
  }

  await client.query("TRUNCATE usage_hourly");
  const values = [...groups.values()];
  const cols = [
    "user_id", "device_id", "provider_account_id", "provider", "account_key", "model", "project", "hour", "source",
    "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "reasoning_tokens", "requests",
    "cost_usd", "updated_at",
  ];
  const BATCH = 400;
  for (let start = 0; start < values.length; start += BATCH) {
    const chunk = values.slice(start, start + BATCH);
    const params = [];
    const tuples = chunk.map((g) => {
      const row = [
        g.user_id, g.device_id, g.provider_account_id, g.provider, g.account_key, g.model, g.project, g.hour, g.source,
        g.input_tokens.toString(), g.output_tokens.toString(), g.cache_read_tokens.toString(),
        g.cache_write_tokens.toString(), g.reasoning_tokens.toString(), g.requests,
        (g.cost_micros / 1e6).toFixed(6), g.updated_at,
      ];
      const marks = row.map((v) => {
        params.push(v);
        return `$${params.length}`;
      });
      return `(${marks.join(",")})`;
    });
    await client.query(
      `INSERT INTO usage_hourly (${cols.join(",")}) VALUES ${tuples.join(",")}`,
      params,
    );
  }

  await client.query("COMMIT");
  console.log(`rewrote ${values.length} rows`);
} catch (e) {
  await client.query("ROLLBACK").catch(() => {});
  console.error("failed:", e instanceof Error ? e.message : e);
  process.exitCode = 1;
} finally {
  client.release();
  await pool.end();
}
