// One-time data migration: Neon Postgres → D1. Run at cutover (MIGRATION_PLAN.md §9), after
// writes to the old stack have stopped.
//
//   # 1. export (reads DATABASE_URL_UNPOOLED or DATABASE_URL; Neon must be reachable)
//   pnpm dlx tsx scripts/migrate-neon-to-d1.mts export  --out dump.json
//   # 2. import into D1 (INSERT OR IGNORE: safe to re-run; existing rows are kept)
//   pnpm dlx tsx scripts/migrate-neon-to-d1.mts import  --in dump.json --target production|staging
//   # 3. verify: per-table row counts + content checksums, D1 vs the dump
//   pnpm dlx tsx scripts/migrate-neon-to-d1.mts verify  --in dump.json --target production|staging
//
// `--target local-test` imports/verifies into a throwaway in-memory D1 (Miniflare) instead —
// used to test the conversion without touching Cloudflare (`selftest` builds a synthetic dump).
//
// Type conversion happens in Postgres during export (timestamptz → epoch ms, boolean → 0/1,
// arrays → JSON text, numeric → float8, uuid → text), so the dump already holds D1-ready values.
import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { execFileSync } from "node:child_process";

const DB_IDS = {
  production: "00000000-0000-0000-0000-000000000001",
  staging: "00000000-0000-0000-0000-000000000000",
} as const;

/** Parents before children (FK order). Primary key columns for verification/sampling. */
const TABLES: { name: string; pk: string[] }[] = [
  { name: "user", pk: ["id"] },
  { name: "session", pk: ["id"] },
  { name: "account", pk: ["id"] },
  { name: "verification", pk: ["id"] },
  { name: "devices", pk: ["id"] },
  { name: "device_codes", pk: ["device_code"] },
  { name: "provider_accounts", pk: ["id"] },
  { name: "usage_hourly", pk: ["device_id", "provider", "account_key", "model", "project", "hour", "source"] },
  { name: "limit_snapshots", pk: ["id"] },
  { name: "limit_history", pk: ["id"] },
  { name: "alert_rules", pk: ["id"] },
  { name: "alert_events", pk: ["id"] },
  { name: "push_subscriptions", pk: ["id"] },
  { name: "user_settings", pk: ["user_id"] },
  { name: "rate_limits", pk: ["key"] },
];

type Value = string | number | null;
type Dump = { exportedAt: string; source: string; tables: Record<string, { columns: string[]; rows: Value[][] }> };

const args = process.argv.slice(2);
const cmd = args[0];
const opt = (n: string) => {
  const i = args.indexOf(n);
  return i >= 0 ? args[i + 1] : undefined;
};
const q = (id: string) => `"${id.replace(/"/g, '""')}"`;

/* ───────── export ───────── */

/** Postgres expression converting a column to its D1 representation. */
function pgExpr(col: string, dataType: string, udt: string): string {
  const c = q(col);
  if (dataType === "timestamp with time zone" || dataType === "timestamp without time zone")
    return `(floor(extract(epoch from ${c}) * 1000))::bigint AS ${c}`;
  if (dataType === "boolean") return `${c}::int AS ${c}`;
  if (dataType === "ARRAY") return `to_json(${c})::text AS ${c}`;
  if (dataType === "numeric" || dataType === "real" || dataType === "double precision") return `${c}::float8 AS ${c}`;
  if (dataType === "uuid" || udt === "uuid") return `${c}::text AS ${c}`;
  return c;
}

async function exportNeon(out: string) {
  const url = process.env.DATABASE_URL_UNPOOLED || process.env.DATABASE_URL;
  if (!url) throw new Error("set DATABASE_URL (or DATABASE_URL_UNPOOLED) to the Neon connection string");
  const { neon } = await import("@neondatabase/serverless");
  const sql = neon(url, { fullResults: false });
  const dump: Dump = { exportedAt: new Date().toISOString(), source: new URL(url).host, tables: {} };
  for (const t of TABLES) {
    const cols = (await sql.query(
      `SELECT column_name, data_type, udt_name FROM information_schema.columns
       WHERE table_schema = 'public' AND table_name = $1 ORDER BY ordinal_position`,
      [t.name],
    )) as { column_name: string; data_type: string; udt_name: string }[];
    if (!cols.length) throw new Error(`table ${t.name} not found in Neon`);
    const select = cols.map((c) => pgExpr(c.column_name, c.data_type, c.udt_name)).join(", ");
    const rows = (await sql.query(`SELECT ${select} FROM ${q(t.name)} ORDER BY ${t.pk.map(q).join(", ")}`)) as Record<
      string,
      unknown
    >[];
    const columns = cols.map((c) => c.column_name);
    dump.tables[t.name] = {
      columns,
      rows: rows.map((r) => columns.map((c) => normalize(r[c]))),
    };
    console.log(`  exported ${t.name}: ${rows.length} rows`);
  }
  writeFileSync(out, JSON.stringify(dump));
  console.log(`wrote ${out}`);
}

function normalize(v: unknown): Value {
  if (v === null || v === undefined) return null;
  if (typeof v === "number" || typeof v === "string") {
    // bigint / float8 arrive as strings from the HTTP driver.
    if (typeof v === "string" && /^-?\d+(\.\d+)?(e[+-]?\d+)?$/i.test(v)) return Number(v);
    return v;
  }
  if (typeof v === "boolean") return v ? 1 : 0;
  if (typeof v === "bigint") return Number(v);
  return JSON.stringify(v);
}

/* ───────── import ───────── */

const lit = (v: Value) =>
  v === null ? "NULL" : typeof v === "number" ? (Number.isFinite(v) ? String(v) : "NULL") : `'${v.replace(/'/g, "''")}'`;

/** INSERT OR IGNORE statements, each under ~90 KB (D1 caps a statement at 100 KB). */
function insertStatements(table: string, columns: string[], rows: Value[][]): string[] {
  const head = `INSERT OR IGNORE INTO ${q(table)} (${columns.map(q).join(", ")}) VALUES `;
  const out: string[] = [];
  let cur: string[] = [];
  let size = head.length;
  for (const r of rows) {
    const tuple = `(${r.map(lit).join(", ")})`;
    if (tuple.length + head.length > 90_000) throw new Error(`a ${table} row exceeds the D1 statement limit`);
    if (cur.length && size + tuple.length + 2 > 90_000) {
      out.push(head + cur.join(", "));
      cur = [];
      size = head.length;
    }
    cur.push(tuple);
    size += tuple.length + 2;
  }
  if (cur.length) out.push(head + cur.join(", "));
  return out;
}

type Target = { run(stmts: string[]): Promise<void>; all(sql: string): Promise<Record<string, unknown>[]>; close(): Promise<void> };

async function target(name: string): Promise<Target> {
  if (name === "local-test") {
    const { startLocalD1 } = await import("./d1-local.mts");
    const { db, dispose } = await startLocalD1();
    return {
      run: async (stmts) => void (await db.batch(stmts.map((s) => db.prepare(s)))),
      all: async (sql) => (await db.prepare(sql).all<Record<string, unknown>>()).results,
      close: dispose,
    };
  }
  const id = DB_IDS[name as keyof typeof DB_IDS];
  if (!id) throw new Error("--target must be production, staging or local-test");
  const cf = (a: string[]) => execFileSync("pnpm", ["exec", "cf", "d1", ...a], { encoding: "utf8", maxBuffer: 256 << 20 });
  return {
    run: async (stmts) => {
      const file = `${process.env.TMPDIR ?? "/tmp"}/tally-d1-batch-${process.pid}.json`;
      writeFileSync(file, JSON.stringify(stmts.map((sql) => ({ sql }))));
      cf(["raw", id, "--batch", `@${file}`, "--quiet"]);
    },
    all: async (sql) => {
      const text = cf(["raw", id, "--sql", sql, "--quiet"]);
      const parsed = JSON.parse(text.slice(text.search(/[[{]/)));
      const first = Array.isArray(parsed) ? parsed[0] : parsed;
      const res = first?.results;
      if (Array.isArray(res)) return res;
      // raw results: { columns, rows }
      return (res?.rows ?? []).map((r: unknown[]) => Object.fromEntries(res.columns.map((c: string, i: number) => [c, r[i]])));
    },
    close: async () => {},
  };
}

async function importDump(file: string, targetName: string) {
  const dump = JSON.parse(readFileSync(file, "utf8")) as Dump;
  const t = await target(targetName);
  try {
    for (const { name } of TABLES) {
      const tbl = dump.tables[name];
      if (!tbl) throw new Error(`dump has no ${name}`);
      const stmts = insertStatements(name, tbl.columns, tbl.rows);
      // A few statements per batch keeps each request well under the API body limit.
      for (let i = 0; i < stmts.length; i += 8) await t.run(stmts.slice(i, i + 8));
      console.log(`  imported ${name}: ${tbl.rows.length} rows in ${stmts.length} statement(s)`);
    }
  } finally {
    if (targetName !== "local-test") await t.close();
    else return t; // selftest verifies on the same in-memory DB
  }
}

/* ───────── verify ───────── */

const canon = (v: unknown) => (v === null || v === undefined ? "∅" : typeof v === "number" ? String(+v.toPrecision(12)) : String(v));

async function verify(file: string, t: Target): Promise<boolean> {
  const dump = JSON.parse(readFileSync(file, "utf8")) as Dump;
  let ok = true;
  for (const { name, pk } of TABLES) {
    const tbl = dump.tables[name]!;
    const [{ n }] = (await t.all(`SELECT count(*) AS n FROM ${q(name)}`)) as { n: number }[];
    // Checksum: sha256 over every row (all columns, canonicalized), ordered by primary key.
    const order = pk.map(q).join(", ");
    const pkIdx = pk.map((c) => tbl.columns.indexOf(c));
    const srcRows = [...tbl.rows].sort((a, b) => {
      for (const i of pkIdx) {
        const x = a[i], y = b[i];
        if (x === y) continue;
        if (x === null) return -1;
        if (y === null) return 1;
        return typeof x === "number" && typeof y === "number" ? x - y : String(x) < String(y) ? -1 : 1;
      }
      return 0;
    });
    const h = (rows: unknown[][]) => createHash("sha256").update(rows.map((r) => r.map(canon).join("\u0001")).join("\u0002")).digest("hex").slice(0, 16);
    const dst = await t.all(`SELECT ${tbl.columns.map(q).join(", ")} FROM ${q(name)} ORDER BY ${order}`);
    const srcSum = h(srcRows);
    const dstSum = h(dst.map((r) => tbl.columns.map((c) => r[c])));
    const good = Number(n) === tbl.rows.length && srcSum === dstSum;
    ok &&= good;
    console.log(`  ${good ? "✓" : "✗"} ${name.padEnd(18)} rows source=${tbl.rows.length} d1=${n}  checksum ${srcSum} ${srcSum === dstSum ? "=" : "≠"} ${dstSum}`);
  }
  return ok;
}

/* ───────── selftest (no Neon / no Cloudflare) ───────── */

function syntheticDump(file: string) {
  const now = Date.UTC(2026, 10, 20, 12);
  const u = "u_selftest", d = "11111111-2222-4333-8444-555555555555", pa = "21111111-2222-4333-8444-555555555555";
  const dump: Dump = { exportedAt: new Date().toISOString(), source: "synthetic", tables: {} };
  const set = (name: string, columns: string[], rows: Value[][]) => (dump.tables[name] = { columns, rows });
  set("user", ["id", "name", "email", "email_verified", "image", "plan", "created_at", "updated_at"], [[u, "O'Brien \"Q\"", "q@example.test", 1, null, "free", now, now]]);
  set("session", ["id", "expires_at", "token", "created_at", "updated_at", "ip_address", "user_agent", "user_id"], [["s1", now + 1e9, "tok", now, now, "1.2.3.4", "ua", u]]);
  set("account", ["id", "account_id", "provider_id", "user_id", "access_token", "refresh_token", "id_token", "access_token_expires_at", "refresh_token_expires_at", "scope", "password", "created_at", "updated_at"], [["a1", u, "credential", u, null, null, null, null, null, null, "salt:hash", now, now]]);
  set("verification", ["id", "identifier", "value", "expires_at", "created_at", "updated_at"], []);
  set("devices", ["id", "user_id", "name", "hostname", "os", "arch", "agent_version", "token_hash", "last_seen_at", "created_at", "revoked_at"], [[d, u, "mac", "mac", "darwin", "arm64", "0.3.8", "h".repeat(64), now, now, null]]);
  set("device_codes", ["device_code", "user_code", "status", "user_id", "device_id", "token_plain", "client_name", "hostname", "os", "arch", "agent_version", "request_country", "request_region", "request_city", "expires_at", "created_at"], [["dc".repeat(21) + "x", "BCDF-GHJK", "consumed", u, d, null, "tally-agent", "mac", "darwin", "arm64", "0.3.8", "US", "TX", "Austin", now, now]]);
  set("provider_accounts", ["id", "user_id", "provider", "account_key", "label", "plan_name", "billing_mode", "plan_monthly_usd", "user_edited", "hidden", "created_at", "updated_at"], [[pa, u, "claude", "acc", "me", "Max", "subscription", 200, 0, 0, now, now]]);
  const usage: Value[][] = [];
  for (let i = 0; i < 3000; i++) usage.push([u, d, pa, "claude", "acc", `m${i % 40}`, `p${i % 7}`, now - (i % 500) * 3600_000, i % 10 ? "local_log" : "billing_api", 100 + i, 50, 0, 0, 0, 1, 0.0123456 * (i % 13)]);
  // usage_hourly PK must be unique: make model unique per row
  usage.forEach((r, i) => (r[5] = `m${i}`));
  set("usage_hourly", ["user_id", "device_id", "provider_account_id", "provider", "account_key", "model", "project", "hour", "source", "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "reasoning_tokens", "requests", "cost_usd", "updated_at"], usage.map((r) => [...r, now]));
  const lim = ["user_id", "device_id", "provider_account_id", "provider", "account_key", "window", "label", "used_percent", "used", "limit", "unit", "resets_at", "captured_at"];
  set("limit_snapshots", ["id", ...lim], [["31111111-2222-4333-8444-555555555555", u, d, pa, "claude", "acc", "session", "5-hour", 85.5, null, null, "percent", now + 3600_000, now]]);
  set("limit_history", ["id", ...lim], [[1, u, d, pa, "claude", "acc", "session", "5-hour", 80.25, null, null, "percent", now, now - 600_000], [2, u, null, null, "claude", "acc", "session", "", 85.5, null, null, "percent", null, now]]);
  set("alert_rules", ["id", "user_id", "kind", "name", "scope", "scope_value", "period", "amount_usd", "cost_basis", "window", "threshold_pct", "channels", "enabled", "created_at"], [["41111111-2222-4333-8444-555555555555", u, "spend", "Budget", "all", null, "month", 100, "real", null, "[50,80,100]", '["email","push"]', 1, now]]);
  set("alert_events", ["id", "rule_id", "user_id", "period_key", "threshold", "value", "message", "fired_at"], [["51111111-2222-4333-8444-555555555555", "41111111-2222-4333-8444-555555555555", u, "2026-11", 50, 51.2, "50% reached", now]]);
  set("push_subscriptions", ["id", "user_id", "endpoint", "p256dh", "auth", "user_agent", "created_at"], [["61111111-2222-4333-8444-555555555555", u, "https://fcm.googleapis.com/fcm/send/x", "p", "a", null, now]]);
  set("user_settings", ["user_id", "timezone", "email_alerts", "push_alerts", "weekly_summary", "currency"], [[u, "America/Chicago", 1, 0, 1, "USD"]]);
  set("rate_limits", ["key", "window_start", "count"], [["k".repeat(64), now, 3]]);
  writeFileSync(file, JSON.stringify(dump));
}

/* ───────── main ───────── */

if (cmd === "export") await exportNeon(opt("--out") ?? "neon-dump.json");
else if (cmd === "import") {
  const r = await importDump(opt("--in") ?? "neon-dump.json", opt("--target") ?? "");
  if (r) await r.close();
} else if (cmd === "verify") {
  const t = await target(opt("--target") ?? "");
  const ok = await verify(opt("--in") ?? "neon-dump.json", t);
  await t.close();
  process.exit(ok ? 0 : 1);
} else if (cmd === "selftest") {
  const file = `${process.env.TMPDIR ?? "/tmp"}/tally-selftest-dump.json`;
  syntheticDump(file);
  const t = (await importDump(file, "local-test"))!;
  const again = insertStatements("user", ["id"], [["x"]]); // shape check
  if (!again[0]!.startsWith("INSERT OR IGNORE")) throw new Error("bad statement shape");
  const ok = await verify(file, t);
  // The imported data must be usable by the app's own queries.
  const rows = await t.all(`SELECT count(*) AS n, sum(cost_usd) AS c FROM usage_hourly WHERE user_id = 'u_selftest'`);
  console.log("  app-shape check:", JSON.stringify(rows[0]));
  await t.close();
  console.log(ok ? "SELFTEST PASSED" : "SELFTEST FAILED");
  process.exit(ok ? 0 : 1);
} else {
  console.error("usage: migrate-neon-to-d1.mts export|import|verify|selftest [--in f] [--out f] [--target production|staging|local-test]");
  process.exit(2);
}
