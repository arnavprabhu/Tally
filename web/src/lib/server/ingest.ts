// /api/ingest payload validation + bulk upserts (SPEC "HTTP API" 4).
import { sql, type SQL } from "drizzle-orm";
import { z } from "zod";
import { runBatch } from "@/db";
import { canonicalModel } from "@/lib/model-name.mjs";
import { isFreeModel } from "@/lib/free-model.mjs";
import { costOf } from "@/lib/list-price.mjs";

export const MAX_USAGE_ROWS = 5000;
export const MAX_LIMIT_ROWS = 500;
export const MAX_ACCOUNT_ROWS = 500;
export const MAX_INGEST_BYTES = 4 * 1024 * 1024;
/** Distinct limit windows (provider, account_key, window) one user may have; new keys beyond it are ignored. */
export const MAX_LIMIT_WINDOWS_PER_USER = 300;
/** Minimum age of a window's last limit_history row before a changed value is appended again. */
export const LIMIT_HISTORY_GAP_MINUTES = 10;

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
export type UsageIn = z.infer<typeof usageSchema> & {
  /** Tokens and list-price value of the part of the row that was free (lib/free-model.mjs). */
  free_tokens: number;
  free_cost_usd: number;
};

/** List price of a canonical model in an hour (lib/list-price.mjs makePricer). */
export type Pricer = (
  provider: string,
  model: string,
  hour: string,
) => { input: number; output: number; cache_read?: number; cache_write?: number } | null;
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
  /** Prices rows reported at $0 that have tokens (a model the agent's table did not know). */
  price?: Pricer | null,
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
    const row: UsageIn = { ...p.data, model: canonicalModel(p.data.model), hour, free_tokens: 0, free_cost_usd: 0 };
    const tokens =
      row.input_tokens + row.output_tokens + row.cache_read_tokens + row.cache_write_tokens + row.reasoning_tokens;
    if (row.cost_usd === 0 && tokens > 0 && price) {
      const pr = price(row.provider, row.model, hour);
      if (pr) row.cost_usd = Math.round(costOf(pr, row) * 1e6) / 1e6;
    }
    // Decided on the raw name: canonicalModel merges free variants and local builds
    // with the paid model.
    if (isFreeModel(p.data.model)) {
      row.free_tokens = tokens;
      row.free_cost_usd = row.cost_usd;
    }
    const k = [row.provider, row.account_key, row.model, row.project, row.hour, row.source].join("\u0000");
    const prev = usage.get(k);
    if (prev) {
      // Two raw names can canonicalise to the same model in one payload; sum them.
      row.input_tokens += prev.input_tokens;
      row.output_tokens += prev.output_tokens;
      row.cache_read_tokens += prev.cache_read_tokens;
      row.cache_write_tokens += prev.cache_write_tokens;
      row.reasoning_tokens += prev.reasoning_tokens;
      row.requests += prev.requests;
      row.cost_usd += prev.cost_usd;
      row.free_tokens += prev.free_tokens;
      row.free_cost_usd += prev.free_cost_usd;
    }
    usage.set(k, row);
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
    opencode: "OpenCode",
    opencodego: "OpenCode Go",
    clinepass: "ClinePass",
    hermes: "Hermes Agent",
    pi: "Pi",
    kimi: "Kimi",
    zai: "z.ai",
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

/** Build every statement of an ingest; executed in one transaction. */
export function buildIngestStatements(userId: string, deviceId: string, d: ParsedIngest): SQL[] {
  const stmts: SQL[] = [];
  const explicit = explicitAccounts(d);
  const implicit = implicitAccounts(d);
  const accountWide = d.usage.filter((r) => r.source !== "local_log");

  if (accountWide.length || d.limits.length) {
    // Serialize this user's ingests that replace account-wide rows or add limit windows.
    // Without it, two machines uploading the same vendor bucket can both run their DELETE
    // before either INSERT commits, and both copies survive (device_id is part of the key);
    // and two concurrent ingests could each admit new limit windows up to the per-user cap.
    // Taken first so it always precedes the row locks the upserts below take.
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
        input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, requests, cost_usd,
        free_tokens, free_cost_usd, updated_at)
      SELECT ${userId}, ${deviceId}::uuid, pa.id, r.provider, r.account_key, r.model, r.project, r.hour, r.source,
        r.input_tokens, r.output_tokens, r.cache_read_tokens, r.cache_write_tokens, r.reasoning_tokens, r.requests, r.cost_usd,
        r.free_tokens, r.free_cost_usd, now()
      FROM jsonb_to_recordset(${json(d.usage)}) AS r(provider text, account_key text, model text, project text,
        hour timestamptz, source text, input_tokens bigint, output_tokens bigint, cache_read_tokens bigint,
        cache_write_tokens bigint, reasoning_tokens bigint, requests int, cost_usd numeric,
        free_tokens bigint, free_cost_usd numeric)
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
        free_tokens = excluded.free_tokens,
        free_cost_usd = excluded.free_cost_usd,
        updated_at = now()`);
  }
  if (d.limits.length) {
    const limitsJson = json(d.limits);
    const recordset = sql`jsonb_to_recordset(${limitsJson}) AS r(provider text, account_key text, "window" text, label text,
        used_percent numeric(7,3), used numeric(18,6), "limit" numeric(18,6), unit text, resets_at timestamptz)`;
    // Latest values: always updated for windows the user already has. New window keys are
    // admitted only while the user has fewer than MAX_LIMIT_WINDOWS_PER_USER (ranked within the
    // batch, so one request can't overshoot; the advisory lock above serializes requests).
    stmts.push(sql`
      INSERT INTO limit_snapshots AS s (user_id, device_id, provider_account_id, provider, account_key, "window", label,
        used_percent, used, "limit", unit, resets_at, captured_at)
      SELECT ${userId}, ${deviceId}::uuid, pa.id, r.provider, r.account_key, r."window", COALESCE(r.label, ''),
        r.used_percent, r.used, r."limit", COALESCE(r.unit, 'percent'), r.resets_at, now()
      FROM (
        SELECT r.*, ex.id IS NOT NULL AS known,
          row_number() OVER (PARTITION BY ex.id IS NULL ORDER BY r.provider, r.account_key, r."window") AS rn
        FROM ${recordset}
        LEFT JOIN limit_snapshots ex ON ex.user_id = ${userId} AND ex.provider = r.provider
          AND ex.account_key = r.account_key AND ex."window" = r."window"
      ) r
      LEFT JOIN provider_accounts pa ON pa.user_id = ${userId} AND pa.provider = r.provider AND pa.account_key = r.account_key
      WHERE r.known
        OR r.rn <= ${MAX_LIMIT_WINDOWS_PER_USER} - (SELECT count(*) FROM limit_snapshots c WHERE c.user_id = ${userId})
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
    // History (sparklines): compared with the window's last history row, not the snapshot.
    // Append when the window has no history yet, when values changed and the last row is at
    // least LIMIT_HISTORY_GAP_MINUTES old, or when resets_at moved (a window reset) and the last
    // row is at least a minute old. So a window writes at most ~6 rows/h on value jitter and
    // ~60/h on resets_at jitter, whatever the request rate. Inner join on limit_snapshots (just
    // upserted) limits history to admitted windows.
    stmts.push(sql`
      INSERT INTO limit_history (user_id, device_id, provider_account_id, provider, account_key, "window", label,
        used_percent, used, "limit", unit, resets_at, captured_at)
      SELECT ${userId}, ${deviceId}::uuid, pa.id, r.provider, r.account_key, r."window", COALESCE(r.label, ''),
        r.used_percent, r.used, r."limit", COALESCE(r.unit, 'percent'), r.resets_at, now()
      FROM ${recordset}
      JOIN limit_snapshots s ON s.user_id = ${userId} AND s.provider = r.provider AND s.account_key = r.account_key
        AND s."window" = r."window"
      LEFT JOIN provider_accounts pa ON pa.user_id = ${userId} AND pa.provider = r.provider AND pa.account_key = r.account_key
      LEFT JOIN LATERAL (
        SELECT h.used_percent, h.used, h."limit", h.resets_at, h.captured_at FROM limit_history h
        WHERE h.user_id = ${userId} AND h.provider = r.provider AND h."window" = r."window"
          AND h.account_key = r.account_key
        ORDER BY h.captured_at DESC LIMIT 1
      ) h ON true
      WHERE h.captured_at IS NULL
        OR (h.captured_at <= now() - make_interval(mins => ${LIMIT_HISTORY_GAP_MINUTES})
          AND (h.used_percent IS DISTINCT FROM r.used_percent OR h.used IS DISTINCT FROM r.used
            OR h."limit" IS DISTINCT FROM r."limit"))
        OR (h.captured_at <= now() - interval '1 minute'
          AND ((h.resets_at IS NULL) <> (r.resets_at IS NULL)
            OR abs(extract(epoch FROM (h.resets_at - r.resets_at))) > 120))`);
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

/** Execute all ingest statements in one transaction. */
export async function applyIngest(userId: string, deviceId: string, d: ParsedIngest): Promise<void> {
  const stmts = buildIngestStatements(userId, deviceId, d);
  await runBatch(stmts);
}
