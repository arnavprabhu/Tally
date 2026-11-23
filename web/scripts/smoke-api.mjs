#!/usr/bin/env node
// End-to-end smoke test of the Tally HTTP API against a running DEV server (never prod:
// it signs up a throwaway user with email+password and uses the dev-only approve endpoint).
//
//   BASE_URL=http://localhost:3101 node scripts/smoke-api.mjs
//   (optional) SMOKE_COOKIE='better-auth.session_token=…'  to reuse an existing session instead of signing up
//   (optional) SMOKE_DEV_LOG=path/to/dev.log  dev-server log to read the verification email link from
import assert from "node:assert/strict";

const BASE = (process.env.BASE_URL || "http://localhost:3101").replace(/\/+$/, "");
if (/vercel\.app|arnavprabhu\.com/.test(BASE) && process.env.SMOKE_ALLOW_REMOTE !== "1") {
  console.error("refusing to run against a deployed URL (set SMOKE_ALLOW_REMOTE=1 to override)");
  process.exit(2);
}

let cookie = process.env.SMOKE_COOKIE || "";
const step = (name) => console.log(`\n▶ ${name}`);
const ok = (msg) => console.log(`  ✓ ${msg}`);

async function call(method, path, { body, token, useCookie, headers = {} } = {}) {
  const h = { "User-Agent": "tally-agent/0.0.0-smoke (test/none)", ...headers };
  if (body !== undefined) h["Content-Type"] = "application/json";
  if (token) h.Authorization = `Bearer ${token}`;
  if (useCookie && cookie) h.Cookie = cookie;
  const res = await fetch(BASE + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body), redirect: "manual" });
  const text = await res.text();
  let json;
  try {
    json = JSON.parse(text);
  } catch {
    json = undefined;
  }
  return { res, status: res.status, text, json };
}

function absorbCookies(res) {
  const set = res.headers.getSetCookie?.() ?? [];
  const jar = new Map(cookie ? cookie.split(/;\s*/).map((c) => c.split(/=(.*)/s).slice(0, 2)) : []);
  for (const c of set) {
    const [kv] = c.split(";");
    const [k, v] = kv.split(/=(.*)/s);
    jar.set(k.trim(), v ?? "");
  }
  cookie = [...jar].filter(([k]) => k).map(([k, v]) => `${k}=${v}`).join("; ");
}

step("health");
{
  const r = await call("GET", "/api/health");
  assert.equal(r.status, 200, r.text);
  assert.equal(r.json.ok, true);
  ok(`db=${r.json.db}`);
}

if (!cookie) {
  step("sign up throwaway user (dev email+password)");
  const email = `smoke+${Date.now()}@example.test`;
  const password = `pw-${Math.random().toString(36).slice(2)}-Aa1!`;
  let r;
  for (let attempt = 1; ; attempt++) {
    r = await call("POST", "/api/auth/sign-up/email", { body: { email, password, name: "Smoke Test" }, headers: { Origin: BASE } });
    // Workers Free: error 1102 when a request exceeds the CPU limit (password hashing). Retry, reported.
    if (r.status === 503 && /1102/.test(r.text) && attempt < 4) {
      console.log(`  ! sign-up hit Cloudflare error 1102 (CPU limit), retry ${attempt}`);
      await new Promise((res) => setTimeout(res, 3000));
      continue;
    }
    break;
  }
  assert.ok(r.status === 200, `sign-up failed ${r.status}: ${r.text.slice(0, 300)}`);
  absorbCookies(r.res);
  if (!cookie.includes("session_token") && process.env.SMOKE_DEV_LOG) {
    // Email verification is required: follow the link the dev server logged (no RESEND_API_KEY
    // → emails go to the console), exactly like clicking it. Verification auto-signs-in.
    const { readFileSync } = await import("node:fs");
    let link;
    for (let i = 0; i < 20 && !link; i++) {
      const log = readFileSync(process.env.SMOKE_DEV_LOG, "utf8");
      const at = log.lastIndexOf(`to=${email}`);
      link = at >= 0 ? /(https?:\/\/[^\s"\\]+\/api\/auth\/verify-email\?[^\s"\\]+)/.exec(log.slice(at))?.[1] : undefined;
      if (!link) await new Promise((r) => setTimeout(r, 250));
    }
    assert.ok(link, "verification link not found in SMOKE_DEV_LOG");
    const v = await call("GET", new URL(link).pathname + new URL(link).search);
    assert.ok(v.status >= 200 && v.status < 400, `verify-email ${v.status}`);
    absorbCookies(v.res);
    ok("verified email via the logged link");
  }
  assert.ok(cookie.includes("session_token"), "no session cookie returned (set SMOKE_DEV_LOG to the dev server log)");
  ok(`signed up ${email}`);
}

step("device start");
const start = await call("POST", "/api/device/start", {
  body: { client_name: "tally-agent", hostname: "smoke-host", os: "linux", arch: "amd64", agent_version: "0.0.0-smoke" },
});
assert.equal(start.status, 200, start.text);
assert.match(start.json.user_code, /^[BCDFGHJKLMNPQRSTVWXZ]{4}-[BCDFGHJKLMNPQRSTVWXZ]{4}$/);
assert.equal(start.json.expires_in, 900);
assert.ok(start.json.verification_uri_complete.endsWith(`/device?code=${start.json.user_code}`));
ok(`user_code=${start.json.user_code} verify=${start.json.verification_uri}`);

step("poll before approval → 428");
{
  const r = await call("POST", "/api/device/poll", { body: { device_code: start.json.device_code } });
  assert.equal(r.status, 428, r.text);
  assert.equal(r.json.error, "authorization_pending");
  ok("authorization_pending");
}

step("approve via dev endpoint (session)");
{
  const r = await call("POST", "/api/dev/approve-device", { body: { user_code: start.json.user_code }, useCookie: true, headers: { Origin: BASE } });
  assert.equal(r.status, 200, r.text);
  ok(`device_id=${r.json.deviceId}`);
}

step("poll → 200 token (once), then 410");
let token;
{
  const r = await call("POST", "/api/device/poll", { body: { device_code: start.json.device_code } });
  assert.equal(r.status, 200, r.text);
  token = r.json.token;
  assert.match(token, /^tly_[A-Za-z0-9_-]{43}$/);
  ok(`token received for ${r.json.user.email}`);
  const again = await call("POST", "/api/device/poll", { body: { device_code: start.json.device_code } });
  assert.equal(again.status, 410, again.text);
  ok("second poll → expired_token");
}

step("agent config (bearer)");
{
  const bad = await call("GET", "/api/agent/config", { token: "tly_" + "x".repeat(43) });
  assert.equal(bad.status, 401);
  const r = await call("GET", "/api/agent/config", { token });
  assert.equal(r.status, 200, r.text);
  ok(JSON.stringify(r.json));
}

step("ingest sample payload");
const hour = new Date(Math.floor(Date.now() / 3600_000) * 3600_000).toISOString();
{
  const payload = {
    agent_version: "0.0.0-smoke",
    device: { hostname: "smoke-host", os: "linux", arch: "amd64" },
    accounts: [{ provider: "claude", account_key: "smoke0000000000a", label: "smoke@example.test", plan_name: "Max 20x", billing_mode: "subscription", plan_monthly_usd: 200 }],
    usage: [
      { provider: "claude", account_key: "smoke0000000000a", model: "claude-sonnet-4-5", project: "Tally", hour, source: "local_log", input_tokens: 1000, output_tokens: 200, cache_read_tokens: 3000, cache_write_tokens: 400, reasoning_tokens: 0, requests: 5, cost_usd: 0.12 },
      { provider: "codex", account_key: "", model: "gpt-5", project: "Tally", hour, source: "local_log", input_tokens: 500, output_tokens: 100, requests: 2, cost_usd: 0.03 },
    ],
    limits: [{ provider: "claude", account_key: "smoke0000000000a", window: "session", label: "5-hour", used_percent: 42.5, used: null, limit: null, unit: "percent", resets_at: new Date(Date.now() + 3 * 3600_000).toISOString() }],
  };
  const r = await call("POST", "/api/ingest", { body: payload, token });
  assert.equal(r.status, 200, r.text);
  assert.deepEqual(r.json.accepted, { usage: 2, limits: 1, accounts: 1 });
  ok(JSON.stringify(r.json));
  const again = await call("POST", "/api/ingest", { body: payload, token });
  assert.equal(again.status, 200, again.text);
  ok("re-ingest idempotent (200)");
  const unauth = await call("POST", "/api/ingest", { body: payload });
  assert.equal(unauth.status, 401);
  ok("no token → 401");
}

step("export.csv (session)");
{
  const from = new Date(Date.now() - 2 * 86400_000).toISOString().slice(0, 10);
  const to = new Date(Date.now() + 86400_000).toISOString().slice(0, 10);
  const r = await call("GET", `/api/export.csv?from=${from}&to=${to}`, { useCookie: true });
  assert.equal(r.status, 200, r.text);
  assert.match(r.res.headers.get("content-type") || "", /text\/csv/);
  const lines = r.text.trim().split(/\r?\n/);
  assert.ok(lines[0].startsWith("period_start,device,provider"));
  assert.equal(lines.length, 3, r.text);
  ok(`${lines.length - 1} rows\n    ${lines.join("\n    ")}`);
  const anon = await call("GET", `/api/export.csv`);
  assert.equal(anon.status, 401);
  ok("anonymous → 401");
}

step("install.sh + pricing");
{
  const r = await call("GET", "/install.sh");
  assert.equal(r.status, 200);
  assert.match(r.res.headers.get("content-type") || "", /text\/x-shellscript/);
  assert.ok(r.text.startsWith("#!/bin/sh"));
  ok(`install.sh ${r.text.length} bytes`);
  const p = await call("GET", "/api/pricing");
  assert.equal(p.status, 200);
  ok(`pricing ${p.text.length} bytes`);
}

console.log("\nALL SMOKE CHECKS PASSED");
