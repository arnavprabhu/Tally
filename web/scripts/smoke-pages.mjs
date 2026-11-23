#!/usr/bin/env node
// Page smoke test: every public page (from the sitemap), the dashboard pages (signed in),
// metadata routes, OG images and static files. Run against a dev server or a staging Worker:
//
//   BASE_URL=http://localhost:3000 SMOKE_DEV_LOG=/path/dev.log node scripts/smoke-pages.mjs
//   BASE_URL=https://tally-staging.<sub>.workers.dev SMOKE_DEV_LOG=tail.log SMOKE_DELAY_MS=1000 node scripts/smoke-pages.mjs
//
// Without a session (no SMOKE_COOKIE / SMOKE_DEV_LOG) the dashboard pages are only checked for
// the login redirect. Never signs up against production.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const BASE = (process.env.BASE_URL || "http://localhost:3000").replace(/\/+$/, "");
let cookie = process.env.SMOKE_COOKIE || "";
const failures = [];
let cpuLimitHits = 0;
const timings = [];

// SMOKE_DELAY_MS paces requests (Workers Free enforces its CPU limit harder under bursts).
const DELAY = Number(process.env.SMOKE_DELAY_MS || 0);

async function get(path, { useCookie = false } = {}) {
  if (DELAY) await new Promise((res) => setTimeout(res, DELAY));
  const t = Date.now();
  const res = await fetch(BASE + path, {
    headers: { ...(useCookie && cookie ? { Cookie: cookie } : {}), "User-Agent": "tally-smoke-pages" },
    redirect: "manual",
  });
  const body = Buffer.from(await res.arrayBuffer());
  timings.push({ path, ms: Date.now() - t, status: res.status });
  return { res, status: res.status, body, text: body.toString("utf8") };
}

function check(path, cond, msg) {
  if (cond) console.log(`  ✓ ${path}`);
  else {
    console.log(`  ✗ ${path}: ${msg}`);
    failures.push(`${path}: ${msg}`);
  }
}

async function signUp() {
  const email = `smoke+${Date.now()}@example.test`;
  const password = `pw-${Math.random().toString(36).slice(2)}-Aa1!`;
  let r;
  for (let attempt = 1; ; attempt++) {
    r = await fetch(`${BASE}/api/auth/sign-up/email`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Origin: BASE },
      body: JSON.stringify({ email, password, name: "Smoke Pages" }),
    });
    // Workers Free kills requests over its CPU limit with error 1102 (password hashing is the
    // heaviest request). Retry, but report it: it is a real failure mode on the Free plan.
    if (r.status === 503 && attempt < 4 && /1102/.test(await r.clone().text())) {
      console.log(`  ! sign-up hit Cloudflare error 1102 (CPU limit), retry ${attempt}`);
      cpuLimitHits++;
      await new Promise((res) => setTimeout(res, 3000));
      continue;
    }
    break;
  }
  if (r.status !== 200) {
    const body = await r.text();
    const code = /error code: (\d+)|Error (\d{4})/i.exec(body);
    throw new Error(`sign-up ${r.status}${code ? ` (Cloudflare error ${code[1] ?? code[2]})` : ""}: ${body.slice(0, 160).replace(/\s+/g, " ")}`);
  }
  let link;
  for (let i = 0; i < 20 && !link; i++) {
    const log = readFileSync(process.env.SMOKE_DEV_LOG, "utf8");
    const at = log.lastIndexOf(`to=${email}`);
    link = at >= 0 ? /(https?:\/\/[^\s"\\]+\/api\/auth\/verify-email\?[^\s"\\]+)/.exec(log.slice(at))?.[1] : undefined;
    if (!link) await new Promise((res) => setTimeout(res, 250));
  }
  assert.ok(link, "verification link not in SMOKE_DEV_LOG");
  const u = new URL(link);
  const v = await fetch(BASE + u.pathname + u.search, { redirect: "manual" });
  cookie = (v.headers.getSetCookie?.() ?? []).map((c) => c.split(";")[0]).join("; ");
  assert.ok(cookie.includes("session_token"), "no session after verification");
  console.log(`  signed in as ${email}`);
}

const looksBroken = (text) =>
  /Application error|Internal Server Error|Unhandled Runtime Error|__next_error__|digest:/.test(text);

console.log(`▶ public pages (${BASE})`);
const sitemap = await get("/sitemap.xml");
check("/sitemap.xml", sitemap.status === 200 && sitemap.text.includes("<urlset"), `status ${sitemap.status}`);
const pages = [...sitemap.text.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => new URL(m[1]).pathname);
const extra = ["/login", "/reset-password", "/device"];
for (const p of [...new Set([...pages, ...extra])]) {
  const r = await get(p);
  if (p === "/device") check(p, r.status === 307 || r.status === 302, `expected login redirect, got ${r.status}`);
  else check(p, r.status === 200 && !looksBroken(r.text), `status ${r.status}`);
}

console.log("▶ metadata, OG images, static files");
const providers = pages.filter((p) => /^\/providers\/[^/]+$/.test(p));
const assets = [
  ["/robots.txt", "text/plain"],
  ["/manifest.webmanifest", "json"],
  ["/llms.txt", "text/plain"],
  ["/llms-full.txt", "text/plain"],
  ["/install.sh", "text/"],
  ["/api/pricing", "json"],
  ["/pricing.json", "json"],
  ["/sw.js", "javascript"],
  ["/icon.svg", "svg"],
  ["/downloads/version.txt", "text/plain"],
  ["/opengraph-image", "image/png"],
  ["/twitter-image", "image/png"],
  ...(providers[0] ? [[`${providers[0]}/opengraph-image`, "image/png"]] : []),
];
for (const [p, type] of assets) {
  const r = await get(p);
  const ct = r.res.headers.get("content-type") ?? "";
  check(p, r.status === 200 && ct.includes(type) && r.body.length > 0, `status ${r.status} type ${ct} bytes ${r.body.length}`);
}
const nf = await get("/definitely-not-a-page");
check("/definitely-not-a-page", nf.status === 404, `expected 404, got ${nf.status}`);
const hdr = (await get("/")).res.headers;
check("security headers", hdr.get("content-security-policy")?.includes("frame-ancestors 'none'") && hdr.get("x-frame-options") === "DENY", "CSP/XFO missing");

console.log("▶ dashboard");
const anon = await get("/dashboard");
check("/dashboard (anonymous)", anon.status === 307 && (anon.res.headers.get("location") ?? "").includes("/login"), `got ${anon.status}`);
if (!cookie && process.env.SMOKE_DEV_LOG) await signUp();
if (cookie) {
  const dash = ["/dashboard", "/dashboard/models", "/dashboard/limits", "/dashboard/machines", "/dashboard/accounts", "/dashboard/alerts", "/dashboard/settings"];
  for (const p of [...dash, "/dashboard?p=today", "/dashboard?p=7d&metric=tokens", "/dashboard/models?p=all", "/device?code=BCDF-GHJK"]) {
    const r = await get(p, { useCookie: true });
    check(p, r.status === 200 && !looksBroken(r.text), `status ${r.status}`);
  }
  const csv = await get(`/api/export.csv?group=day`, { useCookie: true });
  check("/api/export.csv", csv.status === 200 && csv.text.startsWith("period_start"), `status ${csv.status}`);
} else console.log("  (no session: signed-in pages skipped)");

const slow = timings.sort((a, b) => b.ms - a.ms).slice(0, 5);
if (cpuLimitHits) console.log(`\n! ${cpuLimitHits} request(s) hit Cloudflare error 1102 (Workers Free CPU limit)`);
console.log("\nslowest:", slow.map((t) => `${t.path} ${t.ms}ms`).join(", "));
if (failures.length) {
  console.log(`\n${failures.length} FAILED:\n- ${failures.join("\n- ")}`);
  process.exit(1);
}
console.log("\nALL PAGE CHECKS PASSED");
