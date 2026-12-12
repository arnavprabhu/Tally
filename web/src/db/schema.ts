// CONTRACT — shared DB schema for Tally. See /SPEC.md. Change only with lead approval.
import { sql } from "drizzle-orm";
import {
  pgTable,
  text,
  timestamp,
  boolean,
  uuid,
  bigint,
  integer,
  numeric,
  primaryKey,
  uniqueIndex,
  index,
  bigserial,
} from "drizzle-orm/pg-core";

/* ───────────── Better Auth core tables ───────────── */

export const user = pgTable("user", {
  id: text("id").primaryKey(),
  name: text("name").notNull(),
  email: text("email").notNull().unique(),
  emailVerified: boolean("email_verified").notNull().default(false),
  image: text("image"),
  plan: text("plan").notNull().default("free"),
  createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
});

export const session = pgTable("session", {
  id: text("id").primaryKey(),
  expiresAt: timestamp("expires_at", { withTimezone: true }).notNull(),
  token: text("token").notNull().unique(),
  createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  ipAddress: text("ip_address"),
  userAgent: text("user_agent"),
  userId: text("user_id")
    .notNull()
    .references(() => user.id, { onDelete: "cascade" }),
});

export const account = pgTable("account", {
  id: text("id").primaryKey(),
  accountId: text("account_id").notNull(),
  providerId: text("provider_id").notNull(),
  userId: text("user_id")
    .notNull()
    .references(() => user.id, { onDelete: "cascade" }),
  accessToken: text("access_token"),
  refreshToken: text("refresh_token"),
  idToken: text("id_token"),
  accessTokenExpiresAt: timestamp("access_token_expires_at", { withTimezone: true }),
  refreshTokenExpiresAt: timestamp("refresh_token_expires_at", { withTimezone: true }),
  scope: text("scope"),
  password: text("password"),
  createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
});

export const verification = pgTable("verification", {
  id: text("id").primaryKey(),
  identifier: text("identifier").notNull(),
  value: text("value").notNull(),
  expiresAt: timestamp("expires_at", { withTimezone: true }).notNull(),
  createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
});

/* ───────────── Tally app tables ───────────── */

export const devices = pgTable(
  "devices",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    userId: text("user_id")
      .notNull()
      .references(() => user.id, { onDelete: "cascade" }),
    name: text("name").notNull(),
    hostname: text("hostname").notNull().default(""),
    os: text("os").notNull().default(""),
    arch: text("arch").notNull().default(""),
    agentVersion: text("agent_version").notNull().default(""),
    tokenHash: text("token_hash").notNull().unique(),
    lastSeenAt: timestamp("last_seen_at", { withTimezone: true }),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    revokedAt: timestamp("revoked_at", { withTimezone: true }),
  },
  (t) => [index("devices_user_idx").on(t.userId)],
);

export const deviceCodes = pgTable("device_codes", {
  deviceCode: text("device_code").primaryKey(),
  userCode: text("user_code").notNull().unique(),
  status: text("status").notNull().default("pending"), // pending|approved|denied|consumed
  userId: text("user_id").references(() => user.id, { onDelete: "cascade" }),
  deviceId: uuid("device_id").references(() => devices.id, { onDelete: "cascade" }),
  tokenPlain: text("token_plain"),
  clientName: text("client_name").notNull().default("tally-agent"),
  hostname: text("hostname").notNull().default(""),
  os: text("os").notNull().default(""),
  arch: text("arch").notNull().default(""),
  agentVersion: text("agent_version").notNull().default(""),
  // Where the `tally login` request came from (approx. client geolocation, when available).
  // Shown on the approval page so a phished code from elsewhere stands out.
  requestCountry: text("request_country").notNull().default(""),
  requestRegion: text("request_region").notNull().default(""),
  requestCity: text("request_city").notNull().default(""),
  expiresAt: timestamp("expires_at", { withTimezone: true }).notNull(),
  createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
});

export const providerAccounts = pgTable(
  "provider_accounts",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    userId: text("user_id")
      .notNull()
      .references(() => user.id, { onDelete: "cascade" }),
    provider: text("provider").notNull(),
    accountKey: text("account_key").notNull().default(""),
    label: text("label").notNull().default(""),
    planName: text("plan_name"),
    billingMode: text("billing_mode").notNull().default("unknown"), // subscription|api|free|unknown
    planMonthlyUsd: numeric("plan_monthly_usd", { precision: 10, scale: 2, mode: "number" }),
    userEdited: boolean("user_edited").notNull().default(false),
    hidden: boolean("hidden").notNull().default(false),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [uniqueIndex("provider_accounts_uq").on(t.userId, t.provider, t.accountKey)],
);

export const usageHourly = pgTable(
  "usage_hourly",
  {
    userId: text("user_id")
      .notNull()
      .references(() => user.id, { onDelete: "cascade" }),
    deviceId: uuid("device_id")
      .notNull()
      .references(() => devices.id, { onDelete: "cascade" }),
    providerAccountId: uuid("provider_account_id").references(() => providerAccounts.id, {
      onDelete: "set null",
    }),
    provider: text("provider").notNull(),
    accountKey: text("account_key").notNull().default(""),
    model: text("model").notNull().default(""),
    project: text("project").notNull().default(""),
    hour: timestamp("hour", { withTimezone: true }).notNull(),
    source: text("source").notNull().default("local_log"), // local_log|billing_api|provider_api
    inputTokens: bigint("input_tokens", { mode: "number" }).notNull().default(0),
    outputTokens: bigint("output_tokens", { mode: "number" }).notNull().default(0),
    cacheReadTokens: bigint("cache_read_tokens", { mode: "number" }).notNull().default(0),
    cacheWriteTokens: bigint("cache_write_tokens", { mode: "number" }).notNull().default(0),
    reasoningTokens: bigint("reasoning_tokens", { mode: "number" }).notNull().default(0),
    requests: integer("requests").notNull().default(0),
    costUsd: numeric("cost_usd", { precision: 14, scale: 6, mode: "number" }).notNull().default(0),
    // The part of the row that was free (a free or local model, by its raw name; see
    // lib/free-model.mjs): its tokens and their value at list price.
    freeTokens: bigint("free_tokens", { mode: "number" }).notNull().default(0),
    freeCostUsd: numeric("free_cost_usd", { precision: 14, scale: 6, mode: "number" }).notNull().default(0),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    primaryKey({
      name: "usage_hourly_pk",
      columns: [t.deviceId, t.provider, t.accountKey, t.model, t.project, t.hour, t.source],
    }),
    index("usage_hourly_user_hour_idx").on(t.userId, t.hour),
  ],
);

const limitCols = {
  userId: text("user_id")
    .notNull()
    .references(() => user.id, { onDelete: "cascade" }),
  deviceId: uuid("device_id").references(() => devices.id, { onDelete: "set null" }),
  providerAccountId: uuid("provider_account_id").references(() => providerAccounts.id, {
    onDelete: "cascade",
  }),
  provider: text("provider").notNull(),
  accountKey: text("account_key").notNull().default(""),
  window: text("window").notNull(),
  label: text("label").notNull().default(""),
  usedPercent: numeric("used_percent", { precision: 7, scale: 3, mode: "number" }),
  used: numeric("used", { precision: 18, scale: 6, mode: "number" }),
  limit: numeric("limit", { precision: 18, scale: 6, mode: "number" }),
  unit: text("unit").notNull().default("percent"),
  resetsAt: timestamp("resets_at", { withTimezone: true }),
  capturedAt: timestamp("captured_at", { withTimezone: true }).notNull().defaultNow(),
};

export const limitSnapshots = pgTable(
  "limit_snapshots",
  { id: uuid("id").primaryKey().defaultRandom(), ...limitCols },
  (t) => [uniqueIndex("limit_snapshots_uq").on(t.userId, t.provider, t.accountKey, t.window)],
);

export const limitHistory = pgTable(
  "limit_history",
  { id: bigserial("id", { mode: "number" }).primaryKey(), ...limitCols },
  (t) => [index("limit_history_user_idx").on(t.userId, t.provider, t.window, t.capturedAt)],
);

export const alertRules = pgTable(
  "alert_rules",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    userId: text("user_id")
      .notNull()
      .references(() => user.id, { onDelete: "cascade" }),
    kind: text("kind").notNull(), // spend|limit
    name: text("name").notNull().default(""),
    scope: text("scope").notNull().default("all"), // all|provider|account|device
    scopeValue: text("scope_value"),
    period: text("period"), // day|week|month (spend)
    amountUsd: numeric("amount_usd", { precision: 12, scale: 2, mode: "number" }),
    costBasis: text("cost_basis").notNull().default("api_equiv"), // api_equiv|real
    window: text("window"), // limit rules: session|weekly|... or null = any
    thresholdPct: integer("threshold_pct")
      .array()
      .notNull()
      .default(sql`'{50,80,100}'::int[]`),
    channels: text("channels")
      .array()
      .notNull()
      .default(sql`'{email,push}'::text[]`),
    enabled: boolean("enabled").notNull().default(true),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [index("alert_rules_user_idx").on(t.userId)],
);

export const alertEvents = pgTable(
  "alert_events",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    ruleId: uuid("rule_id")
      .notNull()
      .references(() => alertRules.id, { onDelete: "cascade" }),
    userId: text("user_id")
      .notNull()
      .references(() => user.id, { onDelete: "cascade" }),
    periodKey: text("period_key").notNull(),
    threshold: integer("threshold").notNull(),
    value: numeric("value", { precision: 14, scale: 4, mode: "number" }),
    message: text("message").notNull().default(""),
    firedAt: timestamp("fired_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [uniqueIndex("alert_events_uq").on(t.ruleId, t.periodKey, t.threshold)],
);

export const pushSubscriptions = pgTable("push_subscriptions", {
  id: uuid("id").primaryKey().defaultRandom(),
  userId: text("user_id")
    .notNull()
    .references(() => user.id, { onDelete: "cascade" }),
  endpoint: text("endpoint").notNull().unique(),
  p256dh: text("p256dh").notNull(),
  auth: text("auth").notNull(),
  userAgent: text("user_agent"),
  createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
});

export const userSettings = pgTable("user_settings", {
  userId: text("user_id")
    .primaryKey()
    .references(() => user.id, { onDelete: "cascade" }),
  timezone: text("timezone").notNull().default("UTC"),
  emailAlerts: boolean("email_alerts").notNull().default(true),
  pushAlerts: boolean("push_alerts").notNull().default(true),
  weeklySummary: boolean("weekly_summary").notNull().default(false),
  currency: text("currency").notNull().default("USD"),
});

/** Shared fixed-window rate-limit counters (see lib/server/rate-limit.ts). key = sha256 of the logical key. */
export const rateLimits = pgTable("rate_limits", {
  key: text("key").primaryKey(),
  windowStart: timestamp("window_start", { withTimezone: true }).notNull(),
  count: integer("count").notNull().default(0),
});
