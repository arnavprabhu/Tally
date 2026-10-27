import { sendEmail } from "./email";
import { sendPushToUser } from "./push";
import { rateLimit } from "./rate-limit";
import type { UserSettings } from "./settings";
import { getAppUrl } from "./url";

export type Notification = { title: string; body: string; url?: string; tag?: string };

/**
 * Max alert notifications (email/push) per user per hour. Alert keys include
 * agent-supplied values, so a misbehaving or malicious device could otherwise
 * mint endless "new" alerts and spam the owner. Events are still recorded and
 * shown on the dashboard when the cap is hit; only delivery is skipped.
 */
export const NOTIFY_CAP_PER_HOUR = 20;

/** Fan out one notification over the rule's channels, honouring user settings. Never throws. */
export async function notifyUser(
  user: { id: string; email: string },
  settings: UserSettings,
  channels: string[],
  n: Notification,
): Promise<void> {
  const wantsEmail = channels.includes("email") && settings.emailAlerts && Boolean(user.email);
  const wantsPush = channels.includes("push") && settings.pushAlerts;
  if (!wantsEmail && !wantsPush) return;
  const cap = await rateLimit(`notify:${user.id}`, NOTIFY_CAP_PER_HOUR, 3600_000);
  if (!cap.ok) {
    console.warn(`[notify] user=${user.id} over ${NOTIFY_CAP_PER_HOUR}/h cap, skipped: ${n.title}`);
    return;
  }
  const tasks: Promise<unknown>[] = [];
  if (wantsEmail) {
    const link = `${getAppUrl()}${n.url ?? "/dashboard/alerts"}`;
    tasks.push(
      sendEmail({
        to: user.email,
        subject: n.title,
        text: `${n.body}\n\n${link}\n\nManage alerts: ${getAppUrl()}/dashboard/alerts`,
      }),
    );
  }
  if (wantsPush) {
    tasks.push(sendPushToUser(user.id, n));
  }
  const res = await Promise.allSettled(tasks);
  for (const r of res) if (r.status === "rejected") console.error("[notify] failed", r.reason);
}
