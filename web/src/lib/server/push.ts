// Web Push (VAPID). Expired subscriptions (404/410) are deleted. Never throws.
import webpush from "web-push";
import { sql } from "drizzle-orm";
import { queryRows } from "./db-util";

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
    await queryRows(sql`DELETE FROM push_subscriptions WHERE id = ANY(${`{${dead.join(",")}}`}::uuid[])`);
  }
  return { sent, removed: dead.length };
}
