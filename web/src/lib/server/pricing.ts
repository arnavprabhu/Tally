// Pricing table served to agents (copied to web/public/pricing.json at build).
import { env } from "cloudflare:workers";
import { createHash } from "node:crypto";
import { getAppUrl } from "./url";

type Loaded = { json: unknown; text: string; version: string };
let cache: { at: number; value: Loaded | null } | null = null;

/** public/pricing.json from the Worker's static assets (no filesystem on Workers). */
async function loadFromAssets(): Promise<string | null> {
  try {
    const assets = (env as { ASSETS?: { fetch(r: Request): Promise<Response> } }).ASSETS;
    if (!assets) return null;
    const res = await assets.fetch(new Request("https://assets.local/pricing.json"));
    return res.ok ? await res.text() : null;
  } catch {
    return null;
  }
}

async function loadFromOrigin(origin: string): Promise<string | null> {
  try {
    const res = await fetch(`${origin}/pricing.json`, { signal: AbortSignal.timeout(5000) });
    if (!res.ok) return null;
    return await res.text();
  } catch {
    return null;
  }
}

/**
 * Returns parsed pricing JSON (or null when absent) + a version string. Cached 1h
 * per instance (a miss is only cached for a minute). The fallback fetch goes to
 * the configured app URL, never to a request-supplied Host / X-Forwarded-Host,
 * so a forged header can't pin a foreign pricing table into the cache.
 */
export async function getPricing(): Promise<Loaded | null> {
  if (cache && Date.now() - cache.at < (cache.value ? 3600_000 : 60_000)) return cache.value;
  let text = await loadFromAssets();
  if (!text) text = await loadFromOrigin(getAppUrl());
  let value: Loaded | null = null;
  if (text) {
    try {
      const json = JSON.parse(text) as Record<string, unknown>;
      const v = json && typeof json === "object" ? (json.version ?? json.updated_at ?? json.updated) : undefined;
      value = {
        json,
        text,
        version: typeof v === "string" || typeof v === "number" ? String(v) : createHash("sha256").update(text).digest("hex").slice(0, 12),
      };
    } catch {
      value = null;
    }
  }
  cache = { at: Date.now(), value };
  return value;
}
