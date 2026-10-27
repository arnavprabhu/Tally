"use server";

import { and, eq, sql } from "drizzle-orm";
import { revalidatePath } from "next/cache";
import { z } from "zod";
import { db } from "@/db";
import { alertRules } from "@/db/schema";
import { requireUser } from "@/lib/server/session";

const UUID = /^[0-9a-f-]{36}$/i;
/** Alert rules one account may have. */
const MAX_RULES_PER_USER = 100;

const ruleSchema = z.object({
  kind: z.enum(["spend", "limit"]),
  name: z.string().trim().max(80),
  scope: z.enum(["all", "provider", "account", "device"]),
  scopeValue: z.string().trim().max(120).nullable(),
  period: z.enum(["day", "week", "month"]).nullable(),
  amountUsd: z.number().positive().max(1_000_000).nullable(),
  costBasis: z.enum(["api_equiv", "real"]),
  window: z.string().trim().max(40).nullable(),
  thresholdPct: z.array(z.number().int().min(1).max(1000)).min(1).max(10),
  channels: z.array(z.enum(["email", "push"])),
  enabled: z.boolean(),
});

export type RuleFormState = { ok: boolean; error?: string; savedAt?: number };

function parse(fd: FormData) {
  const kind = String(fd.get("kind") ?? "spend");
  const scope = String(fd.get("scope") ?? "all");
  const scopeValue = scope === "all" ? null : String(fd.get(`scope_value_${scope}`) ?? "").trim() || null;
  const thresholds = String(fd.get("thresholds") ?? "")
    .split(/[\s,]+/)
    .filter(Boolean)
    .map(Number)
    .filter((n) => Number.isFinite(n))
    .map(Math.round);
  const amountRaw = String(fd.get("amount_usd") ?? "").trim();
  return ruleSchema.safeParse({
    kind,
    name: String(fd.get("name") ?? ""),
    scope,
    scopeValue,
    period: kind === "spend" ? String(fd.get("period") ?? "month") : null,
    amountUsd: kind === "spend" && amountRaw ? Number(amountRaw) : null,
    costBasis: String(fd.get("cost_basis") ?? "api_equiv"),
    window: kind === "limit" ? String(fd.get("window") ?? "").trim() || null : null,
    thresholdPct: [...new Set(thresholds)].sort((a, b) => a - b),
    channels: fd.getAll("channels").map(String),
    enabled: fd.get("enabled") === "on",
  });
}

export async function saveRule(_prev: RuleFormState, fd: FormData): Promise<RuleFormState> {
  const user = await requireUser("/dashboard/alerts");
  const id = String(fd.get("id") ?? "");
  const p = parse(fd);
  if (!p.success) {
    const issue = p.error.issues[0];
    return { ok: false, error: `${issue.path.join(".") || "form"}: ${issue.message}` };
  }
  const r = p.data;
  if (r.kind === "spend" && r.amountUsd == null) return { ok: false, error: "Budget amount is required" };
  if (r.scope !== "all" && !r.scopeValue) return { ok: false, error: "Pick what this rule applies to" };
  const values = {
    kind: r.kind,
    name:
      r.name ||
      (r.kind === "spend"
        ? `$${r.amountUsd} per ${r.period}`
        : `${r.window ? r.window.replace(/_/g, " ") : "Any"} limit`),
    scope: r.scope,
    scopeValue: r.scopeValue,
    period: r.period,
    amountUsd: r.amountUsd,
    costBasis: r.costBasis,
    window: r.window,
    thresholdPct: r.thresholdPct,
    channels: r.channels,
    enabled: r.enabled,
  };
  if (id && UUID.test(id)) {
    await db
      .update(alertRules)
      .set(values)
      .where(and(eq(alertRules.id, id), eq(alertRules.userId, user.id)));
  } else {
    // Cap check and insert in one transaction under a per-user advisory lock, so concurrent
    // saves can't all pass a stale count (count-then-insert let parallel requests overshoot).
    const results = (await db.batch([
      db.execute(sql`SELECT pg_advisory_xact_lock(hashtextextended(${`tally:alert-rules:${user.id}`}, 0))`),
      db.execute(sql`
        INSERT INTO alert_rules (user_id, kind, name, scope, scope_value, period, amount_usd, cost_basis, "window",
          threshold_pct, channels, enabled)
        SELECT ${user.id}, ${values.kind}, ${values.name}, ${values.scope}, ${values.scopeValue}, ${values.period},
          ${values.amountUsd}::numeric, ${values.costBasis}, ${values.window},
          ${`{${values.thresholdPct.join(",")}}`}::int[], ${`{${values.channels.join(",")}}`}::text[], ${values.enabled}::boolean
        WHERE (SELECT count(*) FROM alert_rules WHERE user_id = ${user.id}) < ${MAX_RULES_PER_USER}
        RETURNING id`),
    ])) as unknown as { rows?: unknown[] }[];
    if (!results[1]?.rows?.length) {
      return { ok: false, error: `You can have up to ${MAX_RULES_PER_USER} alert rules. Delete one first.` };
    }
  }
  revalidatePath("/dashboard/alerts");
  return { ok: true, savedAt: Date.now() };
}

export async function setRuleEnabled(fd: FormData) {
  const user = await requireUser("/dashboard/alerts");
  const id = String(fd.get("id") ?? "");
  if (!UUID.test(id)) return;
  await db
    .update(alertRules)
    .set({ enabled: fd.get("enabled") === "1" })
    .where(and(eq(alertRules.id, id), eq(alertRules.userId, user.id)));
  revalidatePath("/dashboard/alerts");
}

export async function deleteRule(fd: FormData) {
  const user = await requireUser("/dashboard/alerts");
  const id = String(fd.get("id") ?? "");
  if (!UUID.test(id)) return;
  await db.delete(alertRules).where(and(eq(alertRules.id, id), eq(alertRules.userId, user.id)));
  revalidatePath("/dashboard/alerts");
}
