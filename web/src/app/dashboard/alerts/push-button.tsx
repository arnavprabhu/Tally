"use client";

import { useState, useSyncExternalStore } from "react";

type Status = "unsupported" | "denied" | "default" | "granted";

const noop = () => () => {};
function readPermission(): Status {
  if (typeof window === "undefined") return "default";
  if (!("serviceWorker" in navigator) || !("PushManager" in window) || !("Notification" in window)) return "unsupported";
  return Notification.permission as Status;
}

function b64ToUint8(base64: string): Uint8Array<ArrayBuffer> {
  const padding = "=".repeat((4 - (base64.length % 4)) % 4);
  const b64 = (base64 + padding).replace(/-/g, "+").replace(/_/g, "/");
  const raw = atob(b64);
  const out = new Uint8Array(new ArrayBuffer(raw.length));
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

export function PushButton({ enabledInSettings }: { enabledInSettings: boolean }) {
  const initial = useSyncExternalStore(noop, readPermission, () => "default" as Status);
  const [status, setStatus] = useState<Status | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const s = status ?? initial;
  const key = process.env.NEXT_PUBLIC_VAPID_PUBLIC_KEY;

  async function enable() {
    setMsg(null);
    if (!key) {
      setMsg("Push is not configured on this server (missing VAPID key).");
      return;
    }
    setBusy(true);
    try {
      const reg = await navigator.serviceWorker.register("/sw.js");
      await navigator.serviceWorker.ready;
      const perm = await Notification.requestPermission();
      setStatus(perm as Status);
      if (perm !== "granted") {
        setMsg("Permission was not granted.");
        return;
      }
      const subscribe = () => reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: b64ToUint8(key) });
      const post = (s: PushSubscription) =>
        fetch("/api/push/subscribe", {
          method: "POST",
          headers: { "content-type": "application/json" },
          body: JSON.stringify(s.toJSON()),
        });
      let sub = (await reg.pushManager.getSubscription()) ?? (await subscribe());
      let res = await post(sub);
      if (res.status === 409) {
        // This browser's endpoint is registered to another Tally account
        // (shared browser). Drop it and get a fresh endpoint for this one.
        await sub.unsubscribe();
        sub = await subscribe();
        res = await post(sub);
      }
      if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as { error?: string })?.error ?? `HTTP ${res.status}`);
      setMsg("This browser will receive alerts.");
    } catch (e) {
      setMsg(e instanceof Error ? e.message : "Could not enable notifications");
    } finally {
      setBusy(false);
    }
  }

  async function disable() {
    setBusy(true);
    try {
      const reg = await navigator.serviceWorker.getRegistration("/sw.js");
      const sub = await reg?.pushManager.getSubscription();
      if (sub) {
        await fetch(`/api/push/subscribe?endpoint=${encodeURIComponent(sub.endpoint)}`, { method: "DELETE" });
        await sub.unsubscribe();
      }
      setMsg("Unsubscribed this browser.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-wrap items-center gap-3">
      {s === "unsupported" ? (
        <span className="font-mono text-xs text-muted">This browser doesn&apos;t support web push.</span>
      ) : s === "denied" ? (
        <span className="font-mono text-xs">Notifications are blocked for this site in your browser settings.</span>
      ) : (
        <>
          <button type="button" className="btn btn-sm btn-primary" onClick={enable} disabled={busy}>
            {busy ? "Working…" : s === "granted" ? "Re-register this browser" : "Enable browser notifications"}
          </button>
          {s === "granted" && (
            <button type="button" className="btn btn-sm" onClick={disable} disabled={busy}>
              Disable
            </button>
          )}
        </>
      )}
      {!enabledInSettings && <span className="tag tag-muted">push off in settings</span>}
      {msg && (
        <span className="font-mono text-xs" role="status">
          {msg}
        </span>
      )}
    </div>
  );
}
