import { sendEmail } from "./email";
import { sendPushToUser } from "./push";
import type { UserSettings } from "./settings";
import { getAppUrl } from "./url";

export type Notification = { title: string; body: string; url?: string; tag?: string };

/** Fan out one notification over the rule's channels, honouring user settings. Never throws. */
export async function notifyUser(
  user: { id: string; email: string },
  settings: UserSettings,
  channels: string[],
  n: Notification,
): Promise<void> {
  const tasks: Promise<unknown>[] = [];
  if (channels.includes("email") && settings.emailAlerts && user.email) {
    const link = `${getAppUrl()}${n.url ?? "/dashboard/alerts"}`;
    tasks.push(
      sendEmail({
        to: user.email,
        subject: n.title,
        text: `${n.body}\n\n${link}\n\nManage alerts: ${getAppUrl()}/dashboard/alerts`,
      }),
    );
  }
  if (channels.includes("push") && settings.pushAlerts) {
    tasks.push(sendPushToUser(user.id, n));
  }
  const res = await Promise.allSettled(tasks);
  for (const r of res) if (r.status === "rejected") console.error("[notify] failed", r.reason);
}
