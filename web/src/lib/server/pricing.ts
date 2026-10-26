// Pricing table served to agents (copied to web/public/pricing.json at build).
import { readFile } from "node:fs/promises";
import path from "node:path";
import { createHash } from "node:crypto";

type Loaded = { json: unknown; text: string; version: string };
let cache: { at: number; value: Loaded | null } | null = null;

async function loadFromFs(): Promise<string | null> {
  try {
    return await readFile(path.join(process.cwd(), "public", "pricing.json"), "utf8");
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

/** Returns parsed pricing JSON (or null when absent) + a version string. Cached 1h per instance. */
export async function getPricing(origin?: string): Promise<Loaded | null> {
  if (cache && Date.now() - cache.at < 3600_000) return cache.value;
  let text = await loadFromFs();
  if (!text && origin) text = await loadFromOrigin(origin);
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
