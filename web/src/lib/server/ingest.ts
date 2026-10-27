// /api/ingest payload validation + bulk upserts (SPEC "HTTP API" 4).
import { sql, type SQL } from "drizzle-orm";
import { z } from "zod";
import { db } from "@/db";

export const MAX_USAGE_ROWS = 5000;
export const MAX_LIMIT_ROWS = 500;
export const MAX_ACCOUNT_ROWS = 500;
export const MAX_INGEST_BYTES = 4 * 1024 * 1024;

const slug = z
  .string()
  .trim()
  .toLowerCase()
  .min(1)
  .max(64)
  .regex(/^[a-z0-9][a-z0-9_.-]*$/, "invalid provider id");
const accountKey = z.string().trim().max(128).default("");
const shortText = (n: number) =>
  z
    .string()
    .max(n * 4)
    .transform((s) => s.trim().slice(0, n));
const nonNegInt = z.number().int().min(0).max(1e15);
const nullableNum = z.number().finite().min(-1e12).max(1e12).nullable().optional();
const isoDate = z
  .string()
  .max(64)
  .refine((s) => !Number.isNaN(Date.parse(s)), "invalid timestamp");

/** Keep only the last path segment — defence in depth for the privacy rule. */
function basename(s: string): string {
  const parts = s.split(/[\\/]+/).filter(Boolean);
  return (parts[parts.length - 1] ?? "").slice(0, 200);
}

export const accountSchema = z.object({
  provider: slug,
  account_key: accountKey,
  label: shortText(200).optional().default(""),
  plan_name: shortText(100).nullable().optional(),
  billing_mode: z.enum(["subscription", "api", "free", "unknown"]).optional().default("unknown"),
  plan_monthly_usd: z.number().finite().min(0).max(100000).nullable().optional(),
});

export const usageSchema = z.object({
  provider: slug,
  account_key: accountKey,
  model: shortText(200).optional().default(""),
  project: z
    .string()
    .max(4096)
    .optional()
    .default("")
    .transform((s) => basename(s.trim())),
  hour: isoDate,
  source: z.enum(["local_log", "billing_api", "provider_api"]).optional().default("local_log"),
  input_tokens: nonNegInt.optional().default(0),
  output_tokens: nonNegInt.optional().default(0),
  cache_read_tokens: nonNegInt.optional().default(0),
  cache_write_tokens: nonNegInt.optional().default(0),
  reasoning_tokens: nonNegInt.optional().default(0),
  requests: z.number().int().min(0).max(2_000_000_000).optional().default(0),
  cost_usd: z.number().finite().min(0).max(10_000_000).optional().default(0),
});

export const limitSchema = z.object({
  provider: slug,
  account_key: accountKey,
  window: z.string().trim().min(1).max(64),
  label: shortText(100).optional().default(""),
  used_percent: z.number().finite().min(-1000).max(9999).nullable().optional(),
  used: nullableNum,
  limit: nullableNum,
  unit: shortText(32).optional().default("percent"),
  resets_at: isoDate.nullable().optional(),
});

export const ingestSchema = z.object({
  agent_version: z.string().max(32).optional().default(""),
  device: z
    .object({
      hostname: z.string().max(256).optional(),
      os: z.string().max(32).optional(),
      arch: z.string().max(32).optional(),
    })
    .optional()
    .default({}),
  accounts: z.array(z.unknown()).max(MAX_ACCOUNT_ROWS).optional().default([]),
  usage: z.array(z.unknown()).max(MAX_USAGE_ROWS).optional().default([]),
  limits: z.array(z.unknown()).max(MAX_LIMIT_ROWS).optional().default([]),
});

export type AccountIn = z.infer<typeof accountSchema>;
export type UsageIn = z.infer<typeof usageSchema>;
export type LimitIn = z.infer<typeof limitSchema>;

export type ParsedIngest = {
  agentVersion: string;
  device: { hostname?: string; os?: string; arch?: string };
  accounts: AccountIn[];
  usage: UsageIn[];
  limits: LimitIn[];
  rejected: { accounts: number; usage: number; limits: number };
};

/**
 * Validate the envelope strictly (400 on failure) but rows leniently: a bad row is
 * dropped and counted instead of failing the whole batch (so one odd record can't
 * wedge an agent forever). Rows are deduped by their upsert key (last wins).
 */
export function parseIngest(
  body: unknown,
  now = new Date(),
): { ok: true; data: ParsedIngest } | { ok: false; error: string } {
  const env = ingestSchema.safeParse(body);
  if (!env.success) {
    const first = env.error.issues[0];
    return { ok: false, error: `invalid payload: ${first ? `${first.path.join(".")} ${first.message}` : "unknown"}` };
  }
  const rejected = { accounts: 0, usage: 0, limits: 0 };
  const maxFuture = now.getTime() + 2 * 3600_000;

  const accounts = new Map<string, AccountIn>();
  for (const r of env.data.accounts) {
    const p = accountSchema.safeParse(r);
    if (!p.success) {
      rejected.accounts++;
      continue;
    }
    accounts.set(`${p.data.provider}\u0000${p.data.account_key}`, p.data);
  }

  const usage = new Map<string, UsageIn>();
  for (const r of env.data.usage) {
    const p = usageSchema.safeParse(r);
    if (!p.success) {
      rejected.usage++;
      continue;
    }
    const t = Date.parse(p.data.hour);
    if (t > maxFuture || t < Date.UTC(2015, 0, 1)) {
      rejected.usage++;
      continue;
    }
    const hour = new Date(Math.floor(t / 3600_000) * 3600_000).toISOString();
    const row = { ...p.data, hour };
    usage.set([row.provider, row.account_key, row.model, row.project, row.hour, row.source].join("\u0000"), row);
  }

  const limits = new Map<string, LimitIn>();
  for (const r of env.data.limits) {
    const p = limitSchema.safeParse(r);
    if (!p.success) {
      rejected.limits++;
      continue;
    }
    const row = {
      ...p.data,
      resets_at: p.data.resets_at ? new Date(Date.parse(p.data.resets_at)).toISOString() : null,
    };
    limits.set([row.provider, row.account_key, row.window].join("\u0000"), row);
  }

  return {
    ok: true,
    data: {
      agentVersion: env.data.agent_version.trim(),
      device: env.data.device,
      accounts: [...accounts.values()],
      usage: [...usage.values()],
      limits: [...limits.values()],
      rejected,
    },
  };
}

function providerTitle(p: string) {
  const known: Record<string, string> = {
    claude: "Claude",
    codex: "Codex",
    openai: "OpenAI",
    openrouter: "OpenRouter",
    copilot: "Copilot",
    gemini: "Gemini",
    cursor: "Cursor",
  };
  return known[p] ?? p.charAt(0).toUpperCase() + p.slice(1);
}

/** Accounts referenced by usage/limits but not listed explicitly (created with defaults, never updated). */
export function implicitAccounts(d: ParsedIngest): { provider: string; account_key: string; label: string }[] {
  const listed = new Set(d.accounts.map((a) => `${a.provider}\u0000${a.account_key}`));
  const out = new Map<string, { provider: string; account_key: string; label: string }>();
  for (const r of [...d.usage, ...d.limits]) {
    const k = `${r.provider}\u0000${r.account_key}`;
    if (listed.has(k) || out.has(k)) continue;
    out.set(k, {
      provider: r.provider,
      account_key: r.account_key,
      label: r.account_key
        ? `${providerTitle(r.provider)} ${r.account_key.slice(0, 8)}`
        : `${providerTitle(r.provider)} (unknown account)`,
    });
  }
  return [...out.values()];
}

function explicitAccounts(d: ParsedIngest) {
  return d.accounts.map((a) => ({
    provider: a.provider,
    account_key: a.account_key,
    label: a.label || (a.account_key ? "" : `${providerTitle(a.provider)} (unknown account)`),
    plan_name: a.plan_name ?? null,
    billing_mode: a.billing_mode,
    plan_monthly_usd: a.plan_monthly_usd ?? null,
  }));
}

const json = (v: unknown) => sql`${JSON.stringify(v)}::jsonb`;

/** Build every statement of an ingest; executed as one transactional neon batch. */
export function buildIngestStatements(userId: string, deviceId: string, d: ParsedIngest): SQL[] {
  const stmts: SQL[] = [];
  const explicit = explicitAccounts(d);
  const implicit = implicitAccounts(d);
  const accountWide = d.usage.filter((r) => r.source !== "local_log");

  if (accountWide.length) {
    // Serialize this user's ingests that replace account-wide rows. Without it, two
    // machines uploading the same vendor bucket can both run their DELETE before either
    // INSERT commits, and both copies survive (device_id is part of the key). Taken
    // first so it always precedes the row locks the upserts below take.
    stmts.push(sql`SELECT pg_advisory_xact_lock(hashtextextended(${`tally:ingest:${userId}`}, 0))`);
  }

  if (explicit.length) {
    stmts.push(sql`
      INSERT INTO provider_accounts AS pa (user_id, provider, account_key, label, plan_name, billing_mode, plan_monthly_usd)
      SELECT ${userId}, r.provider, r.account_key, COALESCE(r.label, ''), r.plan_name, r.billing_mode, r.plan_monthly_usd
      FROM jsonb_to_recordset(${json(explicit)}) AS r(provider text, account_key text, label text, plan_name text,
                                                     billing_mode text, plan_monthly_usd numeric)
      ON CONFLICT (user_id, provider, account_key) DO UPDATE SET
        label = CASE WHEN pa.user_edited OR excluded.label = '' THEN pa.label ELSE excluded.label END,
        plan_name = CASE WHEN pa.user_edited OR excluded.plan_name IS NULL THEN pa.plan_name ELSE excluded.plan_name END,
        billing_mode = CASE WHEN pa.user_edited OR excluded.billing_mode = 'unknown' THEN pa.billing_mode ELSE excluded.billing_mode END,
        plan_monthly_usd = CASE WHEN pa.user_edited OR excluded.plan_monthly_usd IS NULL THEN pa.plan_monthly_usd ELSE excluded.plan_monthly_usd END,
        updated_at = now()`);
  }
  if (implicit.length) {
    stmts.push(sql`
      INSERT INTO provider_accounts (user_id, provider, account_key, label)
      SELECT ${userId}, r.provider, r.account_key, r.label
      FROM jsonb_to_recordset(${json(implicit)}) AS r(provider text, account_key text, label text)
      ON CONFLICT (user_id, provider, account_key) DO NOTHING`);
  }
  if (d.usage.length) {
    // Vendor-API rows (billing_api / provider_api) describe the whole account, not this machine.
    // If the same account is collected on several machines, keep only the latest device's row
    // per bucket so it is never double counted (serialized by the advisory lock above).
    if (accountWide.length) {
      stmts.push(sql`
        DELETE FROM usage_hourly u
        USING jsonb_to_recordset(${json(accountWide)}) AS r(provider text, account_key text, model text,
          project text, hour timestamptz, source text)
        WHERE u.user_id = ${userId} AND u.device_id <> ${deviceId}::uuid
          AND u.provider = r.provider AND u.account_key = r.account_key AND u.model = r.model
          AND u.project = r.project AND u.hour = r.hour AND u.source = r.source`);
    }
    stmts.push(sql`
      INSERT INTO usage_hourly (user_id, device_id, provider_account_id, provider, account_key, model, project, hour, source,
        input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, requests, cost_usd, updated_at)
      SELECT ${userId}, ${deviceId}::uuid, pa.id, r.provider, r.account_key, r.model, r.project, r.hour, r.source,
        r.input_tokens, r.output_tokens, r.cache_read_tokens, r.cache_write_tokens, r.reasoning_tokens, r.requests, r.cost_usd, now()
      FROM jsonb_to_recordset(${json(d.usage)}) AS r(provider text, account_key text, model text, project text,
        hour timestamptz, source text, input_tokens bigint, output_tokens bigint, cache_read_tokens bigint,
        cache_write_tokens bigint, reasoning_tokens bigint, requests int, cost_usd numeric)
      LEFT JOIN provider_accounts pa ON pa.user_id = ${userId} AND pa.provider = r.provider AND pa.account_key = r.account_key
      ON CONFLICT ON CONSTRAINT usage_hourly_pk DO UPDATE SET
        provider_account_id = excluded.provider_account_id,
        input_tokens = excluded.input_tokens,
        output_tokens = excluded.output_tokens,
        cache_read_tokens = excluded.cache_read_tokens,
        cache_write_tokens = excluded.cache_write_tokens,
        reasoning_tokens = excluded.reasoning_tokens,
        requests = excluded.requests,
        cost_usd = excluded.cost_usd,
        updated_at = now()`);
  }
  if (d.limits.length) {
    const limitsJson = json(d.limits);
    const recordset = sql`jsonb_to_recordset(${limitsJson}) AS r(provider text, account_key text, "window" text, label text,
        used_percent numeric(7,3), used numeric(18,6), "limit" numeric(18,6), unit text, resets_at timestamptz)`;
    // History first (sees the previous snapshot): append only when something changed.
    stmts.push(sql`
      INSERT INTO limit_history (user_id, device_id, provider_account_id, provider, account_key, "window", label,
        used_percent, used, "limit", unit, resets_at, captured_at)
      SELECT ${userId}, ${deviceId}::uuid, pa.id, r.provider, r.account_key, r."window", COALESCE(r.label, ''),
        r.used_percent, r.used, r."limit", COALESCE(r.unit, 'percent'), r.resets_at, now()
      FROM ${recordset}
      LEFT JOIN provider_accounts pa ON pa.user_id = ${userId} AND pa.provider = r.provider AND pa.account_key = r.account_key
      LEFT JOIN limit_snapshots s ON s.user_id = ${userId} AND s.provider = r.provider AND s.account_key = r.account_key
        AND s."window" = r."window"
      WHERE s.id IS NULL
        OR s.used_percent IS DISTINCT FROM r.used_percent
        OR s.used IS DISTINCT FROM r.used
        OR s."limit" IS DISTINCT FROM r."limit"
        OR (s.resets_at IS NULL) <> (r.resets_at IS NULL)
        OR abs(extract(epoch FROM (s.resets_at - r.resets_at))) > 120`);
    stmts.push(sql`
      INSERT INTO limit_snapshots AS s (user_id, device_id, provider_account_id, provider, account_key, "window", label,
        used_percent, used, "limit", unit, resets_at, captured_at)
      SELECT ${userId}, ${deviceId}::uuid, pa.id, r.provider, r.account_key, r."window", COALESCE(r.label, ''),
        r.used_percent, r.used, r."limit", COALESCE(r.unit, 'percent'), r.resets_at, now()
      FROM ${recordset}
      LEFT JOIN provider_accounts pa ON pa.user_id = ${userId} AND pa.provider = r.provider AND pa.account_key = r.account_key
      ON CONFLICT (user_id, provider, account_key, "window") DO UPDATE SET
        device_id = excluded.device_id,
        provider_account_id = excluded.provider_account_id,
        label = excluded.label,
        used_percent = excluded.used_percent,
        used = excluded.used,
        "limit" = excluded."limit",
        unit = excluded.unit,
        resets_at = excluded.resets_at,
        captured_at = now()`);
  }
  const host = d.device.hostname?.trim().slice(0, 128);
  const os = d.device.os?.trim().slice(0, 32);
  const arch = d.device.arch?.trim().slice(0, 32);
  stmts.push(sql`
    UPDATE devices SET last_seen_at = now(),
      agent_version = COALESCE(NULLIF(${d.agentVersion}, ''), agent_version),
      hostname = COALESCE(NULLIF(${host ?? ""}, ''), hostname),
      os = COALESCE(NULLIF(${os ?? ""}, ''), os),
      arch = COALESCE(NULLIF(${arch ?? ""}, ''), arch)
    WHERE id = ${deviceId}::uuid`);
  return stmts;
}

/** Execute all ingest statements in one transactional HTTP round trip. */
export async function applyIngest(userId: string, deviceId: string, d: ParsedIngest): Promise<void> {
  const stmts = buildIngestStatements(userId, deviceId, d);
  const queries = stmts.map((s) => db.execute(s));
  await db.batch(queries as unknown as Parameters<typeof db.batch>[0]);
}
