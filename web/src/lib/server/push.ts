// Web Push (VAPID). Expired subscriptions (404/410) are deleted. Never throws.
import "server-only"; // reads VAPID_PRIVATE_KEY
import webpush from "web-push";
import { sql } from "drizzle-orm";
import { execute, queryRows } from "./db-util";
import { inList } from "./sql";

let configured: boolean | undefined;
function configure(): boolean {
  if (configured !== undefined) return configured;
  const pub = process.env.NEXT_PUBLIC_VAPID_PUBLIC_KEY;
  const priv = process.env.VAPID_PRIVATE_KEY;
  if (!pub || !priv) {
    configured = false;
    return false;
  }
  try {
    let subject = process.env.VAPID_SUBJECT || "mailto:admin@tally.local";
    if (!/^(mailto:|https:)/.test(subject)) subject = `mailto:${subject}`;
    webpush.setVapidDetails(subject, pub, priv);
    configured = true;
  } catch (e) {
    console.error("[push] bad VAPID config", e instanceof Error ? e.message : e);
    configured = false;
  }
  return configured;
}

export type PushPayload = { title: string; body: string; url?: string; tag?: string };

// Browser push services we will send to. Anything else is refused at subscribe
// time and skipped at send time, so a subscription can't point the server at
// an arbitrary host (SSRF with our VAPID signature).
const PUSH_HOSTS = [
  /^fcm\.googleapis\.com$/, // Chrome, Edge (Chromium), Opera, Brave, Samsung
  /^android\.googleapis\.com$/, // legacy GCM endpoints
  /^updates\.push\.services\.mozilla\.com$/, // Firefox
  /^([a-z0-9-]+\.)*push\.apple\.com$/, // Safari (web.push.apple.com)
  /^([a-z0-9-]+\.)*notify\.windows\.com$/, // legacy Edge / WNS
];

export function isAllowedPushEndpoint(endpoint: string): boolean {
  let u: URL;
  try {
    u = new URL(endpoint);
  } catch {
    return false;
  }
  if (u.protocol !== "https:" || u.port !== "" || u.username || u.password) return false;
  const host = u.hostname.toLowerCase();
  return PUSH_HOSTS.some((re) => re.test(host));
}

export async function sendPushToUser(userId: string, payload: PushPayload): Promise<{ sent: number; removed: number }> {
  if (!configure()) {
    console.log(`[push:console] user=${userId} ${payload.title}: ${payload.body}`);
    return { sent: 0, removed: 0 };
  }
  const subs = await queryRows<{ id: string; endpoint: string; p256dh: string; auth: string }>(sql`
    SELECT id, endpoint, p256dh, auth FROM push_subscriptions WHERE user_id = ${userId}`);
  let sent = 0;
  const dead: string[] = [];
  const body = JSON.stringify({ url: "/dashboard/alerts", ...payload });
  await Promise.all(
    subs.map(async (s) => {
      if (!isAllowedPushEndpoint(s.endpoint)) {
        dead.push(String(s.id));
        return;
      }
      try {
        await webpush.sendNotification({ endpoint: s.endpoint, keys: { p256dh: s.p256dh, auth: s.auth } }, body, {
          TTL: 24 * 3600,
          timeout: 10_000,
        });
        sent++;
      } catch (e) {
        const code = (e as { statusCode?: number }).statusCode;
        if (code === 404 || code === 410) dead.push(String(s.id));
        else console.error("[push] send failed", code ?? (e instanceof Error ? e.message : e));
      }
    }),
  );
  if (dead.length) {
    await execute(sql`
      DELETE FROM push_subscriptions WHERE user_id = ${userId} AND id IN ${inList(dead)}`);
  }
  return { sent, removed: dead.length };
}
