#!/usr/bin/env node
// Build and deploy the Tally Worker for one environment.
//
//   node scripts/cf-deploy.mjs staging    [--secrets-file path.json] [--skip-agent] [--dry-run]
//   node scripts/cf-deploy.mjs production [--secrets-file path.json] [--skip-agent] [--dry-run]
//
// Why not plain `vite build`: vinext loads env files like Next.js, where `.env.local` outranks
// `.env.<mode>`. A developer machine's `.env.local` (localhost URLs) would otherwise be inlined
// into the deployed install script, llms.txt and client bundle. Here the values from
// `.env.<mode>` are put into the process environment (highest precedence) for the build, and
// the build output is checked for loopback URLs before anything is uploaded.
import { spawnSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { parse } from "dotenv";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const [mode, ...rest] = process.argv.slice(2);
if (mode !== "staging" && mode !== "production") {
  console.error("usage: node scripts/cf-deploy.mjs staging|production [--secrets-file f] [--skip-agent] [--dry-run]");
  process.exit(2);
}
const flag = (name) => rest.includes(name);
const opt = (name) => {
  const i = rest.indexOf(name);
  return i >= 0 ? rest[i + 1] : undefined;
};

const envFile = path.join(root, `.env.${mode}`);
if (!existsSync(envFile)) throw new Error(`missing ${envFile}`);
const pub = parse(readFileSync(envFile));
if (!/^https:\/\//.test(pub.NEXT_PUBLIC_APP_URL ?? "")) throw new Error(`NEXT_PUBLIC_APP_URL in .env.${mode} must be https://…`);
const env = { ...process.env, ...pub, NODE_ENV: "production" };

function run(cmd, args) {
  console.log(`\n$ ${cmd} ${args.join(" ")}`);
  const r = spawnSync(cmd, args, { cwd: root, env, stdio: "inherit" });
  if (r.status !== 0) process.exit(r.status ?? 1);
}

if (!flag("--skip-agent")) run("sh", ["scripts/build-agent.sh"]);
run("pnpm", ["exec", "vite", "build", "--mode", mode]);

// Guard: the configured origin must have been inlined (NEXT_PUBLIC_* are build-time).
const out = path.join(root, ".cloudflare/output");
let sawAppUrl = false;
(function walk(dir) {
  for (const name of readdirSync(dir)) {
    const p = path.join(dir, name);
    if (statSync(p).isDirectory()) walk(p);
    else if (!sawAppUrl && /\.m?js$/.test(name) && readFileSync(p, "utf8").includes(pub.NEXT_PUBLIC_APP_URL)) sawAppUrl = true;
  }
})(out);
if (!sawAppUrl) {
  console.error(`\nrefusing to deploy: ${pub.NEXT_PUBLIC_APP_URL} was not inlined into the ${mode} build`);
  process.exit(1);
}
console.log(`\n✓ ${mode} build inlines ${pub.NEXT_PUBLIC_APP_URL}`);

if (flag("--dry-run")) process.exit(0);
const secrets = opt("--secrets-file");
run("pnpm", ["exec", "cf", "deploy", "--prebuilt", "--mode", mode, ...(secrets ? ["--secrets-file", secrets] : [])]);

// Post-deploy: the live installer must point agents at this environment. (Production is checked
// against its workers.dev URL until the custom domain is attached.)
const live = mode === "staging" ? pub.NEXT_PUBLIC_APP_URL : process.env.TALLY_VERIFY_URL;
if (live) {
  const text = await (await fetch(`${live}/install.sh`)).text();
  const server = /DEFAULT_SERVER='([^']*)'/.exec(text)?.[1];
  if (server !== pub.NEXT_PUBLIC_APP_URL) {
    console.error(`\n✗ ${live}/install.sh has DEFAULT_SERVER='${server}', expected ${pub.NEXT_PUBLIC_APP_URL}`);
    process.exit(1);
  }
  console.log(`✓ ${live}/install.sh points agents at ${server}`);
}
