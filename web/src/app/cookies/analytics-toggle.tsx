"use client";

import { useState, useSyncExternalStore } from "react";
import { ANALYTICS_OPTOUT_KEY } from "@/components/analytics";

type State = "on" | "off" | "signal";
const noop = () => () => {};
function read(): State {
  try {
    const nav = navigator as Navigator & { globalPrivacyControl?: boolean };
    if (nav.globalPrivacyControl === true || nav.doNotTrack === "1") return "signal";
    return localStorage.getItem(ANALYTICS_OPTOUT_KEY) === "1" ? "off" : "on";
  } catch {
    return "on";
  }
}

export function AnalyticsToggle() {
  const initial = useSyncExternalStore(noop, read, () => "on" as State);
  const [state, setState] = useState<State | null>(null);
  const s = state ?? initial;

  function set(off: boolean) {
    try {
      if (off) localStorage.setItem(ANALYTICS_OPTOUT_KEY, "1");
      else localStorage.removeItem(ANALYTICS_OPTOUT_KEY);
    } catch {
      /* storage unavailable */
    }
    setState(off ? "off" : "on");
  }

  if (s === "signal") {
    return (
      <p className="border-2 border-fg p-3 font-mono text-sm">
        Your browser sends a Global Privacy Control or Do Not Track signal, so analytics are already off in this browser.
      </p>
    );
  }
  return (
    <div className="border-2 border-fg p-3 flex flex-wrap items-center justify-between gap-3">
      <p className="font-mono text-sm" role="status">
        Analytics in this browser: <strong>{s === "off" ? "OFF" : "ON"}</strong>
      </p>
      <button type="button" className="btn btn-sm" onClick={() => set(s !== "off")}>
        {s === "off" ? "Turn analytics back on" : "Turn off analytics"}
      </button>
    </div>
  );
}
