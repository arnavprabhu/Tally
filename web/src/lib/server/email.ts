// Transactional email via Resend. Without RESEND_API_KEY: logs to console in dev and on the
// staging Worker (TALLY_ENV=staging, throwaway accounts only), skips in production. Never throws.
import "server-only"; // reads RESEND_API_KEY
import { Resend } from "resend";

let client: Resend | null | undefined;
function getClient(): Resend | null {
  if (client === undefined) client = process.env.RESEND_API_KEY ? new Resend(process.env.RESEND_API_KEY) : null;
  return client;
}

export type EmailMessage = { to: string; subject: string; text: string; html?: string };

export async function sendEmail(msg: EmailMessage): Promise<{ ok: boolean; id?: string; error?: string }> {
  const c = getClient();
  if (!c) {
    // Never print the body in production: it can contain sign-in and reset links,
    // and logs are readable by anyone with access to the hosting dashboard.
    if (process.env.NODE_ENV === "production" && process.env.TALLY_ENV !== "staging") {
      console.error(`[email] not sent (RESEND_API_KEY missing): ${JSON.stringify(msg.subject)}`);
      return { ok: false, error: "email not configured" };
    }
    console.log(`[email:console] to=${msg.to} subject=${JSON.stringify(msg.subject)}\n${msg.text}`);
    return { ok: true, id: "console" };
  }
  try {
    const res = await c.emails.send({
      from: process.env.EMAIL_FROM || "Tally <onboarding@resend.dev>",
      to: msg.to,
      subject: msg.subject,
      text: msg.text,
      html: msg.html ?? textToHtml(msg.text),
    });
    if (res.error) {
      console.error("[email] resend error", res.error.message);
      return { ok: false, error: res.error.message };
    }
    return { ok: true, id: res.data?.id };
  } catch (e) {
    const m = e instanceof Error ? e.message : String(e);
    console.error("[email] send failed", m);
    return { ok: false, error: m };
  }
}

export function escapeHtml(s: string) {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);
}

/** Minimal brutalist B&W HTML wrapper around plain text. */
export function textToHtml(text: string) {
  const body = escapeHtml(text)
    .split(/\n{2,}/)
    .map((p) => `<p style="margin:0 0 14px">${p.replace(/\n/g, "<br>")}</p>`)
    .join("");
  return `<div style="font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:14px;line-height:1.5;color:#000;background:#fff;border:2px solid #000;padding:20px;max-width:560px">
<div style="font-weight:700;letter-spacing:.08em;text-transform:uppercase;border-bottom:2px solid #000;padding-bottom:8px;margin-bottom:14px">Tally</div>${body}</div>`;
}
