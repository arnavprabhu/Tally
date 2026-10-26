"use client";

import { useActionState, useState } from "react";
import { saveRule, type RuleFormState } from "./actions";

export type RuleDefaults = {
  id?: string;
  kind: "spend" | "limit";
  name: string;
  scope: string;
  scopeValue: string | null;
  period: string | null;
  amountUsd: number | null;
  costBasis: string;
  window: string | null;
  thresholdPct: number[];
  channels: string[];
  enabled: boolean;
};

export type ScopeOptions = {
  providers: { value: string; label: string }[];
  accounts: { value: string; label: string }[];
  devices: { value: string; label: string }[];
  windows: { value: string; label: string }[];
};

export const NEW_RULE: RuleDefaults = {
  kind: "spend",
  name: "",
  scope: "all",
  scopeValue: null,
  period: "month",
  amountUsd: null,
  costBasis: "real",
  window: null,
  thresholdPct: [50, 80, 100],
  channels: ["email", "push"],
  enabled: true,
};

export function RuleForm({
  defaults,
  options,
  onDone,
}: {
  defaults: RuleDefaults;
  options: ScopeOptions;
  onDone?: () => void;
}) {
  const [kind, setKind] = useState(defaults.kind);
  const [scope, setScope] = useState(defaults.scope);
  const [state, action, pending] = useActionState<RuleFormState, FormData>(async (prev, fd) => {
    const r = await saveRule(prev, fd);
    if (r.ok) onDone?.();
    return r;
  }, { ok: false });
  const uid = defaults.id ?? "new";

  const scopeLists: Record<string, { value: string; label: string }[]> = {
    provider: options.providers,
    account: options.accounts,
    device: options.devices,
  };

  return (
    <form action={action} className="grid gap-4" key={state.savedAt ?? 0}>
      {defaults.id && <input type="hidden" name="id" value={defaults.id} />}
      <div className="flex flex-wrap gap-4 items-end">
        <fieldset>
          <legend className="label text-muted mb-1">Type</legend>
          <div className="seg" role="radiogroup">
            {(["spend", "limit"] as const).map((k) => (
              <label key={k} aria-checked={kind === k} role="radio" className="cursor-pointer">
                <input
                  type="radio"
                  name="kind"
                  value={k}
                  checked={kind === k}
                  onChange={() => setKind(k)}
                  className="sr-only"
                />
                {k === "spend" ? "Spend budget" : "Plan limit"}
              </label>
            ))}
          </div>
        </fieldset>
        <label className="grid gap-1 flex-1 min-w-[200px]">
          <span className="label text-muted">Name (optional)</span>
          <input name="name" defaultValue={defaults.name} maxLength={80} className="input input-sm" placeholder={kind === "spend" ? "Monthly AI budget" : "Claude weekly"} />
        </label>
      </div>

      <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <label className="grid gap-1">
          <span className="label text-muted">Applies to</span>
          <select name="scope" value={scope} onChange={(e) => setScope(e.target.value)} className="select select-sm">
            <option value="all">Everything</option>
            <option value="provider">One provider</option>
            <option value="account">One account</option>
            <option value="device">One machine</option>
          </select>
        </label>
        {scope !== "all" && (
          <label className="grid gap-1">
            <span className="label text-muted">Which {scope}</span>
            <select
              name={`scope_value_${scope}`}
              defaultValue={defaults.scope === scope ? (defaults.scopeValue ?? "") : ""}
              className="select select-sm"
              required
            >
              <option value="" disabled>
                Select…
              </option>
              {scopeLists[scope].map((o) => (
                <option key={o.value} value={o.value}>
                  {o.label}
                </option>
              ))}
            </select>
          </label>
        )}

        {kind === "spend" ? (
          <>
            <label className="grid gap-1">
              <span className="label text-muted">Budget $</span>
              <input
                name="amount_usd"
                type="number"
                min="0.01"
                step="0.01"
                required
                defaultValue={defaults.amountUsd ?? ""}
                className="input input-sm text-right"
                placeholder="100.00"
              />
            </label>
            <label className="grid gap-1">
              <span className="label text-muted">Per</span>
              <select name="period" defaultValue={defaults.period ?? "month"} className="select select-sm">
                <option value="day">Day</option>
                <option value="week">Week</option>
                <option value="month">Month</option>
              </select>
            </label>
            <label className="grid gap-1">
              <span className="label text-muted">Cost basis</span>
              <select name="cost_basis" defaultValue={defaults.costBasis} className="select select-sm">
                <option value="real">Real spend</option>
                <option value="api_equiv">API-equivalent value</option>
              </select>
            </label>
          </>
        ) : (
          <label className="grid gap-1">
            <span className="label text-muted">Window</span>
            <select name="window" defaultValue={defaults.window ?? ""} className="select select-sm">
              <option value="">Any window</option>
              {options.windows.map((w) => (
                <option key={w.value} value={w.value}>
                  {w.label}
                </option>
              ))}
            </select>
          </label>
        )}
        <label className="grid gap-1">
          <span className="label text-muted">Notify at % (comma list)</span>
          <input
            name="thresholds"
            defaultValue={defaults.thresholdPct.join(", ")}
            className="input input-sm"
            pattern="[0-9 ,]+"
            required
          />
        </label>
      </div>

      <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
        <span className="label text-muted">Channels</span>
        {(["email", "push"] as const).map((c) => (
          <label key={c} className="flex items-center gap-2 cursor-pointer">
            <input type="checkbox" name="channels" value={c} defaultChecked={defaults.channels.includes(c)} className="check" />
            <span className="label">{c}</span>
          </label>
        ))}
        <label className="flex items-center gap-2 cursor-pointer">
          <input type="checkbox" name="enabled" defaultChecked={defaults.enabled} className="check" id={`en-${uid}`} />
          <span className="label">Enabled</span>
        </label>
        <div className="ml-auto flex items-center gap-3">
          {state.error && (
            <span role="alert" className="font-mono text-xs border-2 border-fg px-2 py-1">
              <span className="font-bold">ERR</span> {state.error}
            </span>
          )}
          {state.ok && !pending && <span className="font-mono text-xs" role="status">Saved ✓</span>}
          <button type="submit" className="btn btn-primary btn-sm" disabled={pending}>
            {pending ? "Saving…" : defaults.id ? "Save rule" : "Create rule"}
          </button>
        </div>
      </div>
    </form>
  );
}

export function EditRule({ defaults, options }: { defaults: RuleDefaults; options: ScopeOptions }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" className="btn btn-sm" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        {open ? "Close" : "Edit"}
      </button>
      {open && (
        <div className="basis-full mt-4 pt-4 border-t-2 border-fg">
          <RuleForm defaults={defaults} options={options} onDone={() => setOpen(false)} />
        </div>
      )}
    </>
  );
}
