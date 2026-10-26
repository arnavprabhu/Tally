"use client";

import { useSyncExternalStore } from "react";
import { fmtDuration } from "@/lib/data/format";

// One shared 1s ticker for every countdown on the page.
let now = 0;
const subs = new Set<() => void>();
let timer: ReturnType<typeof setInterval> | null = null;

function subscribe(cb: () => void) {
  subs.add(cb);
  if (!timer) {
    now = Date.now();
    timer = setInterval(() => {
      now = Date.now();
      subs.forEach((s) => s());
    }, 1000);
  }
  return () => {
    subs.delete(cb);
    if (subs.size === 0 && timer) {
      clearInterval(timer);
      timer = null;
    }
  };
}
const getNow = () => {
  if (!now) now = Date.now();
  return now;
};
const getServerNow = () => 0;

export function useNow(): number {
  return useSyncExternalStore(subscribe, getNow, getServerNow);
}

export function Countdown({ to, prefix = "" }: { to: string | null; prefix?: string }) {
  const t = useNow();
  if (!to) return <span className="text-muted">—</span>;
  const target = Date.parse(to);
  if (t === 0) {
    return (
      <time dateTime={to} className="font-mono tabular-nums text-muted">
        {prefix}··:··
      </time>
    );
  }
  const ms = target - t;
  return (
    <time dateTime={to} className="font-mono tabular-nums" title={new Date(target).toString()}>
      {ms <= 0 ? "RESET DUE" : `${prefix}${fmtDuration(ms)}`}
    </time>
  );
}
