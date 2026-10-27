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

export function PrivateAnalytics() {
  return <Analytics beforeSend={beforeSend} />;
}
