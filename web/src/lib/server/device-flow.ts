// OAuth-style device authorization flow for the `tally` agent. See SPEC "HTTP API" 1–3.
import { sql } from "drizzle-orm";
import { randomUUID } from "node:crypto";
import { batch, bool, execute, queryRows, toDate } from "./db-util";
import { formatGeo, type RequestGeo } from "./http";
import { sendEmail } from "./email";
import { sendPushToUser } from "./push";
import { getUserSettings } from "./settings";
import { getAppUrl } from "./url";
import {
  generateDeviceCode,
  generateDeviceToken,
  generateUserCode,
  normalizeUserCode,
  randomUrlToken,
  sha256Hex,
} from "./tokens";

export const DEVICE_CODE_TTL_SECONDS = 15 * 60;
export const DEVICE_POLL_INTERVAL_SECONDS = 3;
/** Active (non-revoked) machines one account may have. */
export const MAX_ACTIVE_DEVICES_PER_USER = 100;

export type DeviceStartInput = {
  client_name?: string;
  hostname?: string;
  os?: string;
  arch?: string;
  agent_version?: string;
};

const clip = (s: unknown, n: number) => (typeof s === "string" ? s.trim().slice(0, n) : "");

export async function startDeviceCode(input: DeviceStartInput, geo: RequestGeo = { country: "", region: "", city: "" }) {
  const deviceCode = generateDeviceCode();
  const clientName = clip(input.client_name, 64) || "tally-agent";
  const hostname = clip(input.hostname, 128);
  const os = clip(input.os, 32);
  const arch = clip(input.arch, 32);
  const agentVersion = clip(input.agent_version, 32);
  for (let attempt = 0; attempt < 6; attempt++) {
    const userCode = generateUserCode();
    const rows = await queryRows<{ user_code: string }>(sql`
      INSERT INTO device_codes (device_code, user_code, status, client_name, hostname, os, arch, agent_version,
                                request_country, request_region, request_city, expires_at)
      VALUES (${deviceCode}, ${userCode}, 'pending', ${clientName}, ${hostname}, ${os}, ${arch}, ${agentVersion},
              ${geo.country}, ${geo.region}, ${geo.city},
              ${Date.now() + DEVICE_CODE_TTL_SECONDS * 1000})
      ON CONFLICT (user_code) DO NOTHING
      RETURNING user_code`);
    if (rows.length) return { deviceCode, userCode, expiresIn: DEVICE_CODE_TTL_SECONDS };
  }
  throw new Error("could not allocate user code");
}

export type PollResult =
  | { status: 200; token: string; deviceId: string; user: { email: string; name: string } }
  | { status: 428; error: "authorization_pending" }
  | { status: 403; error: "access_denied" }
  | { status: 410; error: "expired_token" }
  | { status: 400; error: "invalid_device_code" };

export async function pollDeviceCode(deviceCode: string): Promise<PollResult> {
  if (!deviceCode || deviceCode.length > 128) return { status: 400, error: "invalid_device_code" };
  // The device token is minted here, not at approval, so the plaintext never sits in
  // the database: atomically consume an approved, unexpired code and swap the device's
  // placeholder hash for the hash of the new token (returned exactly once).
  const token = generateDeviceToken();
  const tokenHash = sha256Hex(token);
  const now = Date.now();
  // One D1 batch = one serialized transaction: swap the token hash in only while the code is
  // still approved and unexpired, then consume the code. A concurrent poll sees it consumed.
  const [, , consumed] = await batch<{ device_id: string; email: string; name: string }>([
    sql`
      UPDATE devices SET token_hash = ${tokenHash}
      WHERE revoked_at IS NULL AND EXISTS (
        SELECT 1 FROM device_codes dc
        WHERE dc.device_code = ${deviceCode} AND dc.status = 'approved' AND dc.expires_at > ${now}
          AND dc.device_id = devices.id AND dc.user_id = devices.user_id)`,
    sql`
      UPDATE device_codes SET status = 'consumed', token_plain = NULL
      WHERE device_code = ${deviceCode} AND status = 'approved' AND expires_at > ${now}`,
    sql`
      SELECT d.id AS device_id, u.email, u.name
      FROM device_codes dc JOIN devices d ON d.id = dc.device_id AND d.user_id = dc.user_id
      JOIN "user" u ON u.id = d.user_id
      WHERE dc.device_code = ${deviceCode} AND dc.status = 'consumed' AND d.token_hash = ${tokenHash}`,
  ]);
  if (consumed?.length) {
    const c = consumed[0]!;
    return { status: 200, token, deviceId: String(c.device_id), user: { email: c.email, name: c.name } };
  }
  const rows = await queryRows<{ status: string; expired: number }>(sql`
    SELECT status, (expires_at <= ${Date.now()}) AS expired FROM device_codes WHERE device_code = ${deviceCode}`);
  const row = rows[0];
  if (!row) return { status: 400, error: "invalid_device_code" };
  if (row.status === "denied") return { status: 403, error: "access_denied" };
  if (row.status === "consumed" || bool(row.expired)) return { status: 410, error: "expired_token" };
  return { status: 428, error: "authorization_pending" };
}

export type DeviceCodeInfo = {
  userCode: string;
  status: "pending" | "approved" | "denied" | "consumed";
  expired: boolean;
  clientName: string;
  hostname: string;
  os: string;
  arch: string;
  agentVersion: string;
  /** Where the `tally login` request came from (edge geolocation, approximate). */
  requestGeo: RequestGeo;
  expiresAt: Date;
  createdAt: Date;
};

/**
 * For the /device page: what is this code (no secrets returned). Pass
 * `forUserId` to only match a code that this user approved or denied (used for
 * the post-approval confirmation, so it can never describe someone else's code).
 */
export async function lookupDeviceCode(
  userCodeInput: string,
  opts: { forUserId?: string } = {},
): Promise<DeviceCodeInfo | null> {
  const userCode = normalizeUserCode(userCodeInput);
  if (!userCode) return null;
  const owner = opts.forUserId ? sql` AND user_id = ${opts.forUserId}` : sql``;
  const rows = await queryRows<Record<string, unknown>>(sql`
    SELECT user_code, status, (expires_at <= ${Date.now()}) AS expired, client_name, hostname, os, arch, agent_version,
           request_country, request_region, request_city, expires_at, created_at
    FROM device_codes WHERE user_code = ${userCode}${owner}`);
  const r = rows[0];
  if (!r) return null;
  return {
    userCode: String(r.user_code),
    status: r.status as DeviceCodeInfo["status"],
    expired: bool(r.expired),
    clientName: String(r.client_name ?? ""),
    hostname: String(r.hostname ?? ""),
    os: String(r.os ?? ""),
    arch: String(r.arch ?? ""),
    agentVersion: String(r.agent_version ?? ""),
    requestGeo: {
      country: String(r.request_country ?? ""),
      region: String(r.request_region ?? ""),
      city: String(r.request_city ?? ""),
    },
    expiresAt: toDate(r.expires_at)!,
    createdAt: toDate(r.created_at)!,
  };
}

export type ApproveResult =
  | { ok: true; deviceId: string; hostname: string; name: string }
  | { ok: false; error: "invalid_code" | "not_found" | "expired" | "already_used" | "denied" | "too_many_devices" };

async function whyNot(
  userCode: string,
): Promise<{ ok: false; error: "not_found" | "denied" | "already_used" | "expired" }> {
  const info = await lookupDeviceCode(userCode);
  if (!info) return { ok: false, error: "not_found" };
  if (info.status === "denied") return { ok: false, error: "denied" };
  if (info.status !== "pending") return { ok: false, error: "already_used" };
  if (info.expired) return { ok: false, error: "expired" };
  return { ok: false, error: "not_found" };
}

/**
 * Approve a pending code for `userId`: creates the devices row (name = hostname)
 * with an unusable placeholder token hash. The real token is minted and its hash
 * swapped in when the agent polls (pollDeviceCode), so no usable token is ever
 * stored in plaintext.
 */
export async function approveDeviceCode(userId: string, userCodeInput: string): Promise<ApproveResult> {
  const userCode = normalizeUserCode(userCodeInput);
  if (!userCode) return { ok: false, error: "invalid_code" };
  const active = await queryRows<{ n: number | string }>(sql`
    SELECT count(*) AS n FROM devices WHERE user_id = ${userId} AND revoked_at IS NULL`);
  if (Number(active[0]?.n ?? 0) >= MAX_ACTIVE_DEVICES_PER_USER) return { ok: false, error: "too_many_devices" };
  // Hash of a random value nobody keeps: no token can match it.
  const tokenHash = sha256Hex(`pending:${randomUrlToken(32)}`);
  const deviceId = randomUUID();
  const now = Date.now();
  // One D1 batch (transaction): create the device from the still-pending code, then mark the
  // code approved and pointing at it (devices row first, for the device_codes.device_id FK).
  const [rows] = await batch<{ id: string; hostname: string; name: string }>([
    sql`
      INSERT INTO devices (id, user_id, name, hostname, os, arch, agent_version, token_hash)
      SELECT ${deviceId}, ${userId}, COALESCE(NULLIF(c.hostname, ''), 'machine'), c.hostname, c.os, c.arch, c.agent_version, ${tokenHash}
      FROM device_codes c
      WHERE c.user_code = ${userCode} AND c.status = 'pending' AND c.expires_at > ${now}
      RETURNING id, hostname, name`,
    sql`
      UPDATE device_codes
      SET status = 'approved', user_id = ${userId}, token_plain = NULL, device_id = ${deviceId}
      WHERE user_code = ${userCode} AND status = 'pending' AND expires_at > ${now}
        AND EXISTS (SELECT 1 FROM devices WHERE id = ${deviceId})`,
  ]);
  const r = rows?.[0];
  if (!r) return whyNot(userCode);
  return { ok: true, deviceId: String(r.id), hostname: r.hostname, name: r.name };
}

export async function denyDeviceCode(
  userId: string,
  userCodeInput: string,
): Promise<{ ok: true } | { ok: false; error: "invalid_code" | "not_found" | "expired" | "already_used" | "denied" }> {
  const userCode = normalizeUserCode(userCodeInput);
  if (!userCode) return { ok: false, error: "invalid_code" };
  const rows = await queryRows<{ user_code: string }>(sql`
    UPDATE device_codes SET status = 'denied', user_id = ${userId}
    WHERE user_code = ${userCode} AND status = 'pending' AND expires_at > ${Date.now()}
    RETURNING user_code`);
  if (rows.length) return { ok: true };
  return whyNot(userCode);
}

/** Cron cleanup: drop codes that expired over an hour ago. */
export async function deleteExpiredDeviceCodes(): Promise<number> {
  return execute(sql`DELETE FROM device_codes WHERE expires_at < ${Date.now() - 3600_000}`);
}

/**
 * Security notice after a machine finishes linking (its token was just minted).
 * `linkedFrom` is the location of the agent's own poll request, which is where the
 * new token actually went, so a phished approval shows up as "linked from <elsewhere>".
 * Sent by email always, and by web push when the user has push enabled. Never throws.
 */
export async function notifyDeviceLinked(deviceId: string, linkedFrom: RequestGeo): Promise<void> {
  try {
    const rows = await queryRows<{ user_id: string; email: string; hostname: string; os: string; arch: string }>(sql`
      SELECT d.user_id, u.email, d.hostname, d.os, d.arch
      FROM devices d JOIN "user" u ON u.id = d.user_id
      WHERE d.id = ${deviceId}`);
    const r = rows[0];
    if (!r) return;
    const where = formatGeo(linkedFrom) || "an unknown location";
    const machine = `${r.hostname || "A machine"}${r.os ? ` (${r.os}${r.arch ? `/${r.arch}` : ""})` : ""}`;
    const when = new Date().toISOString().replace("T", " ").slice(0, 16) + " UTC";
    const manage = `${getAppUrl()}/dashboard/machines`;
    const tasks: Promise<unknown>[] = [
      sendEmail({
        to: r.email,
        subject: "New machine linked to your Tally account",
        text:
          `${machine} was linked to your Tally account (${r.email}) at ${when}, from ${where}.\n\n` +
          `The name and system are reported by the machine itself; the location is approximate.\n` +
          `A linked machine can upload usage numbers to your account.\n\n` +
          `If you didn't just run \`tally login\` and approve it, revoke it now:\n${manage}`,
      }),
    ];
    const settings = await getUserSettings(r.user_id);
    if (settings.pushAlerts) {
      tasks.push(
        sendPushToUser(r.user_id, {
          title: "New machine linked",
          body: `${machine} from ${where}. Not you? Revoke it under Machines.`,
          url: "/dashboard/machines",
          tag: `device-linked:${deviceId}`,
        }),
      );
    }
    await Promise.allSettled(tasks);
  } catch (e) {
    console.error("[device] link notice failed", e instanceof Error ? e.message : e);
  }
}
