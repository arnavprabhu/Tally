"use client";

import { useActionState, useEffect, useRef, useState } from "react";
import { saveSettings, type SettingsState } from "./actions";

export function SettingsForm({
  zones,
  timezone,
  hasSettings,
  emailAlerts,
  pushAlerts,
  weeklySummary,
}: {
  zones: string[];
  timezone: string;
  hasSettings: boolean;
  emailAlerts: boolean;
  pushAlerts: boolean;
  weeklySummary: boolean;
}) {
  const [state, action, pending] = useActionState<SettingsState, FormData>(saveSettings, { ok: false });
  const sel = useRef<HTMLSelectElement>(null);
  const [browserTz, setBrowserTz] = useState<string | null>(null);

  useEffect(() => {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    // Defaults to the browser's zone until the user saves a choice.
    if (!hasSettings && sel.current && tz && zones.includes(tz)) sel.current.value = tz;
    queueMicrotask(() => setBrowserTz(tz));
  }, [hasSettings, zones]);

  return (
    <form action={action} className="grid gap-6">
      <div className="grid md:grid-cols-[1fr_auto] gap-3 items-end">
        <label className="grid gap-1">
          <span className="label text-muted">Time zone · day boundaries & charts</span>
          <select ref={sel} name="timezone" defaultValue={timezone} className="select">
            {zones.map((z) => (
              <option key={z} value={z}>
                {z.replace(/_/g, " ")}
              </option>
            ))}
          </select>
        </label>
        {browserTz && (
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => {
              if (sel.current) sel.current.value = browserTz;
            }}
          >
            Use browser ({browserTz})
          </button>
        )}
      </div>
      {!hasSettings && (
        <p className="font-mono text-xs border-2 border-dashed border-fg p-2">
          Not saved yet — the dashboard uses UTC until you save.
        </p>
      )}

      <fieldset>
        <legend className="label text-muted mb-2">Notifications</legend>
        <div className="grid gap-[2px] bg-fg border-2 border-fg">
        {[
          ["email_alerts", "Email alerts", "Budget & limit alerts by email", emailAlerts],
          ["push_alerts", "Push alerts", "Browser/phone notifications (enable per device on Alerts)", pushAlerts],
          ["weekly_summary", "Weekly summary", "A Monday email with last week's totals", weeklySummary],
        ].map(([name, label, help, on]) => (
          <label key={name as string} className="bg-bg flex items-center gap-4 p-3 cursor-pointer">
            <input type="checkbox" name={name as string} defaultChecked={on as boolean} className="check" />
            <span className="grid">
              <span className="label">{label as string}</span>
              <span className="text-xs text-muted">{help as string}</span>
            </span>
          </label>
        ))}
        </div>
      </fieldset>

      <div className="flex items-center gap-3">
        <button type="submit" className="btn btn-primary" disabled={pending}>
          {pending ? "Saving…" : "Save settings"}
        </button>
        {state.ok && !pending && (
          <span className="font-mono text-xs" role="status">
            Saved ✓
          </span>
        )}
        {state.error && (
          <span className="font-mono text-xs" role="alert">
            ERR {state.error}
          </span>
        )}
      </div>
    </form>
  );
}
