"use client";

import { useSyncExternalStore } from "react";
import { THEME_KEY, type ThemePref } from "./theme";

const listeners = new Set<() => void>();

function read(): ThemePref {
  try {
    const v = localStorage.getItem(THEME_KEY);
    return v === "light" || v === "dark" ? v : "system";
  } catch {
    return "system";
  }
}

function write(pref: ThemePref) {
  const root = document.documentElement;
  try {
    if (pref === "system") {
      localStorage.removeItem(THEME_KEY);
      document.cookie = `${THEME_KEY}=; path=/; max-age=0; samesite=lax`;
      root.removeAttribute("data-theme");
    } else {
      localStorage.setItem(THEME_KEY, pref);
      document.cookie = `${THEME_KEY}=${pref}; path=/; max-age=31536000; samesite=lax`;
      root.setAttribute("data-theme", pref);
    }
  } catch {
    /* storage disabled — still apply for this page */
    if (pref === "system") root.removeAttribute("data-theme");
    else root.setAttribute("data-theme", pref);
  }
  listeners.forEach((l) => l());
}

function subscribe(cb: () => void) {
  listeners.add(cb);
  const onStorage = (e: StorageEvent) => {
    if (e.key === THEME_KEY) {
      const v = read();
      if (v === "system") document.documentElement.removeAttribute("data-theme");
      else document.documentElement.setAttribute("data-theme", v);
      cb();
    }
  };
  window.addEventListener("storage", onStorage);
  return () => {
    listeners.delete(cb);
    window.removeEventListener("storage", onStorage);
  };
}

const OPTIONS: { value: ThemePref; label: string; glyph: string }[] = [
  { value: "system", label: "Auto", glyph: "◐" },
  { value: "light", label: "Light", glyph: "○" },
  { value: "dark", label: "Dark", glyph: "●" },
];

export function ThemeToggle({ compact = false }: { compact?: boolean }) {
  const pref = useSyncExternalStore(subscribe, read, () => "system" as ThemePref);
  return (
    <div className="seg" role="radiogroup" aria-label="Color theme">
      {OPTIONS.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={pref === o.value}
          onClick={() => write(o.value)}
          title={`${o.label} theme`}
          className={compact ? "!px-2.5" : undefined}
        >
          <span aria-hidden="true" className={compact ? "" : "mr-1.5"}>
            {o.glyph}
          </span>
          {compact ? <span className="sr-only">{o.label}</span> : o.label}
        </button>
      ))}
    </div>
  );
}
