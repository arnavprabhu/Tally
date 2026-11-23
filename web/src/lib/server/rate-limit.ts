// Fixed-window rate limiter.
//
// shared (default): counters live in Postgres (`rate_limits`), so every
// serverless instance sees the same count. Each instance also keeps an
// in-memory copy so an instance that has already seen the key go over the
// limit rejects without a DB round trip. If the DB call fails the in-memory
// count decides (falls back to per-instance limiting rather than failing
// closed on a DB blip) unless `failClosed` is set, in which case the request
// is rejected. Use failClosed for security-sensitive limits (sign-in, device
// approval); keep the default for availability-sensitive ones (ingest).
//
// shared: false: in-memory only. Use for keys an attacker can mint for free
// (e.g. unknown device codes), where a DB row per key would itself be abuse.
import { sql } from "drizzle-orm";
import { queryRows } from "./db-util";
import { sha256Hex } from "./tokens";

type Bucket = { count: number; resetAt: number };
const buckets = new Map<string, Bucket>();
let lastSweep = 0;
/** Hard cap on in-memory buckets per instance, so minted keys can't grow the map without bound. */
const MAX_BUCKETS = 20_000;

export type RateLimitResult = { ok: boolean; retryAfter: number };

function sweep(now: number) {
  lastSweep = now;
  for (const [k, b] of buckets) if (b.resetAt <= now) buckets.delete(k);
}

function memoryHit(key: string, limit: number, windowMs: number, now: number): RateLimitResult {
  if (now - lastSweep > 60_000) sweep(now);
  let b = buckets.get(key);
  if (!b || b.resetAt <= now) {
    if (!b && buckets.size >= MAX_BUCKETS) {
      sweep(now);
      // Still full: evict the oldest entries (Map iterates in insertion order).
      for (const k of buckets.keys()) {
        if (buckets.size < MAX_BUCKETS * 0.9) break;
        buckets.delete(k);
      }
    }
    b = { count: 0, resetAt: Math.floor(now / windowMs) * windowMs + windowMs };
    buckets.set(key, b);
  }
  b.count++;
  if (b.count > limit) return { ok: false, retryAfter: Math.max(1, Math.ceil((b.resetAt - now) / 1000)) };
  return { ok: true, retryAfter: 0 };
}

/**
 * Read-only check of this instance's in-memory bucket: true once `key` has
 * already been hit `limit` times in the current window. No DB call, no increment.
 */
export function peekLimited(key: string, limit: number): RateLimitResult {
  const now = Date.now();
  const b = buckets.get(key);
  if (b && b.resetAt > now && b.count >= limit) {
    return { ok: false, retryAfter: Math.max(1, Math.ceil((b.resetAt - now) / 1000)) };
  }
  return { ok: true, retryAfter: 0 };
}

export async function rateLimit(
  key: string,
  limit: number,
  windowMs: number,
  opts: { shared?: boolean; failClosed?: boolean } = {},
): Promise<RateLimitResult> {
  const now = Date.now();
  const local = memoryHit(key, limit, windowMs, now);
  if (!local.ok || opts.shared === false) return local;

  const windowStart = Math.floor(now / windowMs) * windowMs;
  const resetAt = windowStart + windowMs;
  try {
    const rows = await queryRows<{ count: number | string }>(sql`
      INSERT INTO rate_limits (key, window_start, count)
      VALUES (${sha256Hex(key)}, ${new Date(windowStart).toISOString()}::timestamptz, 1)
      ON CONFLICT (key) DO UPDATE SET
        count = CASE WHEN excluded.window_start > rate_limits.window_start THEN 1 ELSE rate_limits.count + 1 END,
        window_start = GREATEST(rate_limits.window_start, excluded.window_start)
      RETURNING count`);
    const count = Number(rows[0]?.count ?? 0);
    // Keep the local bucket at least as high as the shared count.
    const b = buckets.get(key);
    if (b && b.count < count) b.count = count;
    if (count > limit) return { ok: false, retryAfter: Math.max(1, Math.ceil((resetAt - now) / 1000)) };
    return { ok: true, retryAfter: 0 };
  } catch (e) {
    if (opts.failClosed) {
      console.error("[rate-limit] shared store failed, rejecting (fail closed)", e instanceof Error ? e.message : e);
      return { ok: false, retryAfter: 5 };
    }
    console.error("[rate-limit] shared store failed, using per-instance count", e instanceof Error ? e.message : e);
    return local;
  }
}

/** Cron cleanup: drop windows that ended over a day ago. */
export async function deleteStaleRateLimits(): Promise<number> {
  const rows = await queryRows(sql`
    DELETE FROM rate_limits WHERE window_start < now() - interval '1 day' RETURNING 1 AS x`);
  return rows.length;
}

export function rateLimitResponse(retryAfter: number) {
  return Response.json(
    { error: "rate_limited" },
    { status: 429, headers: { "Retry-After": String(retryAfter), "Cache-Control": "private, no-store" } },
  );
}
