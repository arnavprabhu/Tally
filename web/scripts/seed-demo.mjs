#!/usr/bin/env node
// Seed ~30 days of demo data for an existing user (sign up first via /login in dev).
//   node scripts/seed-demo.mjs you@example.com [--days 30] [--reset]
// Uses DATABASE_URL from web/.env.local. Idempotent: demo devices are recreated, accounts upserted.
import { config } from "dotenv";
import { Pool } from "pg";
import { createHash, randomUUID } from "node:crypto";
import { fileURLToPath } from "node:url";
import path from "node:path";

const here = path.dirname(fileURLToPath(import.meta.url));
config({ path: path.join(here, "..", ".env.local"), quiet: true });

const args = process.argv.slice(2);
const email = args.find((a) => !a.startsWith("--"));
const days = Number(args[args.indexOf("--days") + 1]) || 30;
if (!email) {
  console.error("usage: node scripts/seed-demo.mjs <email> [--days 30]");
  process.exit(1);
}
if (!process.env.DATABASE_URL) {
  console.error("DATABASE_URL missing (web/.env.local)");
  process.exit(1);
}
const pool = new Pool({
  connectionString: process.env.DATABASE_URL,
  ssl: /(^|@)(localhost|127\.0\.0\.1|\[::1\])(:|\/)/.test(process.env.DATABASE_URL) ? false : undefined,
});
const q = async (text, params = []) => (await pool.query(text, params)).rows;

// deterministic PRNG
let seed = 42;
const rnd = () => ((seed = (seed * 1664525 + 1013904223) % 4294967296) / 4294967296);

const users = await q(`SELECT id FROM "user" WHERE email = $1`, [email]);
if (!users.length) {
  console.error(`no user with email ${email} — sign up first`);
  process.exit(1);
}
const userId = users[0].id;
const key = (s) => createHash("sha256").update(s).digest("hex").slice(0, 16);

// ── devices (recreate demo ones) ──
await q(`DELETE FROM devices WHERE user_id = $1 AND token_hash LIKE 'demo-%'`, [userId]);
const devices = [
  { name: "dev-macbook", hostname: "dev-macbook", os: "darwin", arch: "arm64", weight: 1, seen: 3 },
  { name: "build-box", hostname: "build-box.lan", os: "linux", arch: "amd64", weight: 0.45, seen: 40 },
];
for (const d of devices) {
  d.id = randomUUID();
  await q(
    `INSERT INTO devices (id, user_id, name, hostname, os, arch, agent_version, token_hash, last_seen_at, created_at)
     VALUES ($1,$2,$3,$4,$5,$6,'0.1.0',$7, now() - ($8 || ' minutes')::interval, now() - interval '${days + 2} days')`,
    [d.id, userId, d.name, d.hostname, d.os, d.arch, "demo-" + key(d.id), String(d.seen)],
  );
}

// ── provider accounts ──
const accounts = [
  { provider: "claude", account_key: key("claude:me"), label: "me@personal.dev", plan_name: "Max 20x", billing_mode: "subscription", price: 200 },
  { provider: "codex", account_key: key("codex:me"), label: "me@personal.dev", plan_name: "Plus", billing_mode: "subscription", price: 20 },
  { provider: "cursor", account_key: key("cursor:work"), label: "me@work.co", plan_name: "Pro", billing_mode: "subscription", price: 20 },
  { provider: "openrouter", account_key: key("openrouter:key"), label: "OpenRouter key", plan_name: "Pay as you go", billing_mode: "api", price: null },
  { provider: "openai", account_key: key("openai:org"), label: "Acme Org", plan_name: "API", billing_mode: "api", price: null },
];
for (const a of accounts) {
  const r = await q(
    `INSERT INTO provider_accounts (user_id, provider, account_key, label, plan_name, billing_mode, plan_monthly_usd, created_at, updated_at)
     VALUES ($1,$2,$3,$4,$5,$6,$7, now() - interval '${days + 2} days', now())
     ON CONFLICT (user_id, provider, account_key) DO UPDATE SET updated_at = now()
     RETURNING id`,
    [userId, a.provider, a.account_key, a.label, a.plan_name, a.billing_mode, a.price],
  );
  a.id = r[0].id;
}
const acc = Object.fromEntries(accounts.map((a) => [a.provider, a]));

// models: [provider, model, $/M in, out, cache read, cache write, share of provider traffic]
const MODELS = {
  claude: [
    ["claude-sonnet-4-5", 3, 15, 0.3, 3.75, 0.7],
    ["claude-opus-4-1", 15, 75, 1.5, 18.75, 0.22],
    ["claude-haiku-4-5", 1, 5, 0.1, 1.25, 0.08],
  ],
  codex: [
    ["gpt-5-codex", 1.25, 10, 0.125, 0, 0.8],
    ["gpt-5", 1.25, 10, 0.125, 0, 0.2],
  ],
  cursor: [["cursor-auto", 1.25, 6, 0.25, 0, 1]],
  openrouter: [
    ["deepseek/deepseek-chat", 0.27, 1.1, 0.07, 0, 0.6],
    ["google/gemini-2.5-pro", 1.25, 10, 0.31, 0, 0.4],
  ],
  openai: [["gpt-4.1-mini", 0.4, 1.6, 0.1, 0, 1]],
};
const PROJECTS = ["Tally", "website", "infra", "ml-notebooks", ""];
// provider daily volume (input tokens, millions) baseline
const VOLUME = { claude: 70, codex: 26, cursor: 8, openrouter: 4, openai: 2 };

const now = new Date();
const startHour = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate(), now.getUTCHours()));
const rows = [];
for (let h = days * 24; h >= 0; h--) {
  const hour = new Date(startHour.getTime() - h * 3600_000);
  const localH = (hour.getUTCHours() + 24 - 5) % 24; // ~US Central work day
  const dow = new Date(hour.getTime() - 5 * 3600_000).getUTCDay();
  const weekend = dow === 0 || dow === 6;
  const active = localH >= 9 && localH <= 23 ? 1 : localH <= 1 ? 0.3 : 0;
  if (!active) continue;
  const dayBoost = 0.6 + 0.8 * Math.sin((h / 24) * 0.9) ** 2;
  for (const d of devices) {
    for (const [provider, models] of Object.entries(MODELS)) {
      if (d.name === "build-box" && (provider === "cursor" || provider === "openai")) continue;
      if (rnd() < (weekend ? 0.65 : 0.25)) continue;
      const vol = (VOLUME[provider] / 15) * active * dayBoost * d.weight * (weekend ? 0.4 : 1) * (0.4 + rnd() * 1.2);
      for (const [model, pin, pout, pcr, pcw, share] of models) {
        if (rnd() > share + 0.15) continue;
        const project = PROJECTS[Math.floor(rnd() * (provider === "cursor" ? 2 : PROJECTS.length))];
        const input = Math.round(vol * share * 1e6 * 0.08);
        const cacheRead = Math.round(vol * share * 1e6 * (provider === "claude" ? 0.85 : 0.5));
        const cacheWrite = provider === "claude" ? Math.round(vol * share * 1e6 * 0.07) : 0;
        const output = Math.round(vol * share * 1e6 * 0.025);
        const reasoning = provider === "codex" ? Math.round(output * 0.4) : 0;
        const requests = Math.max(1, Math.round(vol * share * 40));
        const cost = (input * pin + output * pout + cacheRead * pcr + cacheWrite * pcw) / 1e6;
        rows.push([userId, d.id, acc[provider].id, provider, acc[provider].account_key, model, project, hour.toISOString(), "local_log", input, output, cacheRead, cacheWrite, reasoning, requests, cost.toFixed(6)]);
      }
    }
  }
}
// billing_api rows for OpenAI (actual billed $ per day, one row at 00:00 UTC)
for (let dd = days; dd >= 1; dd--) {
  const day = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() - dd));
  rows.push([userId, devices[0].id, acc.openai.id, "openai", acc.openai.account_key, "gpt-4.1-mini", "", day.toISOString(), "billing_api", 0, 0, 0, 0, 0, 0, (0.4 + rnd() * 1.6).toFixed(6)]);
}

const COLS = "user_id, device_id, provider_account_id, provider, account_key, model, project, hour, source, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, requests, cost_usd";
for (let i = 0; i < rows.length; i += 400) {
  const chunk = rows.slice(i, i + 400);
  const params = [];
  const values = chunk.map((r) => {
    const base = params.length;
    params.push(...r);
    return `(${r.map((_, j) => `$${base + j + 1}`).join(",")})`;
  });
  await q(
    `INSERT INTO usage_hourly (${COLS}) VALUES ${values.join(",")}
     ON CONFLICT ON CONSTRAINT usage_hourly_pk DO UPDATE SET
       input_tokens = EXCLUDED.input_tokens, output_tokens = EXCLUDED.output_tokens,
       cache_read_tokens = EXCLUDED.cache_read_tokens, cache_write_tokens = EXCLUDED.cache_write_tokens,
       reasoning_tokens = EXCLUDED.reasoning_tokens, requests = EXCLUDED.requests, cost_usd = EXCLUDED.cost_usd, updated_at = now()`,
    params,
  );
}

// ── limits ──
const inH = (h) => new Date(now.getTime() + h * 3600_000).toISOString();
const LIMITS = [
  ["claude", "session", "5-hour", 64, null, null, "percent", inH(2.3), 5],
  ["claude", "weekly", "Weekly", 41, null, null, "percent", inH(24 * 3.2), 168],
  ["claude", "weekly_opus", "Weekly · Opus", 87, null, null, "percent", inH(24 * 3.2), 168],
  ["codex", "primary", "5-hour", 18, null, null, "percent", inH(4.1), 5],
  ["codex", "secondary", "Weekly", 52, null, null, "percent", inH(24 * 5.5), 168],
  ["cursor", "monthly", "Monthly requests", null, 412, 500, "requests", inH(24 * 11), 720],
  ["openrouter", "credits", "Credits", null, null, 17.58, "usd", null, 0], // balance left (used=null)
];
await q(`DELETE FROM limit_history WHERE user_id = $1`, [userId]);
for (const [provider, window, label, pct, used, limit, unit, resetsAt, periodH] of LIMITS) {
  const a = acc[provider];
  await q(
    `INSERT INTO limit_snapshots (user_id, device_id, provider_account_id, provider, account_key, "window", label, used_percent, used, "limit", unit, resets_at, captured_at)
     VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12, now())
     ON CONFLICT (user_id, provider, account_key, "window") DO UPDATE SET
       label = EXCLUDED.label, used_percent = EXCLUDED.used_percent, used = EXCLUDED.used, "limit" = EXCLUDED."limit",
       unit = EXCLUDED.unit, resets_at = EXCLUDED.resets_at, captured_at = now()`,
    [userId, devices[0].id, a.id, provider, a.account_key, window, label, pct, used, limit, unit, resetsAt],
  );
  // history: every 2h for 7 days, sawtooth that resets each period
  const hist = [];
  for (let k = 7 * 12; k >= 0; k--) {
    let v;
    if (periodH > 0) {
      const phase = ((7 * 24 - k * 2) % periodH) / periodH;
      v = Math.min(100, phase * (pct ?? (used / limit) * 100) * 1.25 + rnd() * 4);
    } else v = Math.max(0, 25 - k * 0.2 - rnd());
    hist.push(v);
  }
  const params = [];
  const values = hist.map((v, k) => {
    const t = new Date(now.getTime() - (hist.length - 1 - k) * 2 * 3600_000).toISOString();
    const b = params.length;
    if (unit === "usd" && used == null) params.push(userId, a.id, provider, a.account_key, window, label, null, null, Math.max(0, v), unit, t);
    else if (unit === "usd") params.push(userId, a.id, provider, a.account_key, window, label, null, v, limit, unit, t);
    else if (unit === "requests") params.push(userId, a.id, provider, a.account_key, window, label, null, Math.round((v / 100) * limit), limit, unit, t);
    else params.push(userId, a.id, provider, a.account_key, window, label, v, null, null, unit, t);
    return `(${Array.from({ length: 11 }, (_, j) => `$${b + j + 1}`).join(",")})`;
  });
  await q(
    `INSERT INTO limit_history (user_id, provider_account_id, provider, account_key, "window", label, used_percent, used, "limit", unit, captured_at) VALUES ${values.join(",")}`,
    params,
  );
}

console.log(`seeded ${rows.length} usage rows, ${devices.length} devices, ${accounts.length} accounts, ${LIMITS.length} limits for ${email}`);
await pool.end();
