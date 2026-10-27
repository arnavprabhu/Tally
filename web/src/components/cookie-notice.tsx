"use client";

import Link from "next/link";
import { useState, useSyncExternalStore } from "react";

// Informational cookie notice. Tally only sets strictly necessary cookies (sign-in,
// security) and a theme preference, and its analytics are cookie-free, so no
// consent is required; this tells visitors so and links to the full policy.
const KEY = "tally-cookie-notice";
const noop = () => () => {};
const readDismissed = () => {
  try {
    return localStorage.getItem(KEY) === "1";
  } catch {
    return true;
  }
};

export function CookieNotice() {
  const stored = useSyncExternalStore(noop, readDismissed, () => true);
  const [closed, setClosed] = useState(false);
  if (stored || closed) return null;

  function dismiss() {
    try {
      localStorage.setItem(KEY, "1");
    } catch {
      /* private mode: just hide for this page view */
    }
    setClosed(true);
  }

  return (
    <div
      role="region"
      aria-label="Cookie notice"
      className="fixed bottom-3 left-3 right-3 sm:left-auto sm:max-w-[440px] z-40 panel bg-bg shadow-hard"
    >
      <div className="p-4 grid gap-3">
        <p className="text-sm">
          <span className="label mr-2">Cookies</span>
          Tally uses only the cookies it needs to sign you in and keep your account secure, plus a theme preference.
          Analytics are cookie-free. No advertising or cross-site tracking cookies.
        </p>
        <div className="flex items-center justify-between gap-3">
          <Link href="/cookies" className="link font-mono text-xs uppercase tracking-wider">
            Cookie policy
          </Link>
          <button type="button" className="btn btn-sm btn-primary" onClick={dismiss}>
            OK
          </button>
        </div>
      </div>
    </div>
  );
}
