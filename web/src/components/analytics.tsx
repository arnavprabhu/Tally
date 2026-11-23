"use client";

// Vercel Web Analytics with three privacy guards:
//  1. Query strings and fragments are stripped before an event is sent, so tokens
//     in URLs (password reset, device codes) never reach analytics.
//  2. Global Privacy Control and Do Not Track turn analytics off.
//  3. A per-browser opt-out (set on /cookies) turns analytics off.
import { Analytics, type BeforeSendEvent } from "@vercel/analytics/next";

export const ANALYTICS_OPTOUT_KEY = "tally-analytics-optout";

export function analyticsBlocked(): boolean {
  try {
    const nav = navigator as Navigator & { globalPrivacyControl?: boolean };
    if (nav.globalPrivacyControl === true || nav.doNotTrack === "1") return true;
    return localStorage.getItem(ANALYTICS_OPTOUT_KEY) === "1";
  } catch {
    return false;
  }
}

function beforeSend(event: BeforeSendEvent): BeforeSendEvent | null {
  if (analyticsBlocked()) return null;
  try {
    const u = new URL(event.url);
    u.search = "";
    u.hash = "";
    return { ...event, url: u.toString() };
  } catch {
    return null;
  }
}

/**
 * Vercel Web Analytics only works on Vercel (its script is served from /_vercel/insights),
 * so it is off on Cloudflare Workers. Set NEXT_PUBLIC_VERCEL_ANALYTICS=1 to render it when
 * deploying to Vercel. Cloudflare Web Analytics is the replacement (see MIGRATION_PLAN.md).
 */
export function PrivateAnalytics() {
  if (process.env.NEXT_PUBLIC_VERCEL_ANALYTICS !== "1") return null;
  return <Analytics beforeSend={beforeSend} />;
}
