import type { Metadata } from "next";
import { pageUser } from "@/lib/data/auth";
import { accountDisplay, getSettings, listAccounts, listDevices } from "@/lib/data/common";
import { listRules, recentEvents } from "@/lib/data/alerts";
import { getLimits, windowLabel } from "@/lib/data/limits";
import { fmtDateTime, fmtUsd, providerName } from "@/lib/data/format";
import { SubmitButton } from "@/components/submit-button";
import { EmptyState, PageHeader, Panel } from "@/components/dashboard/ui";
import { deleteRule, setRuleEnabled } from "./actions";
import { EditRule, NEW_RULE, RuleForm, type RuleDefaults, type ScopeOptions } from "./rule-form";
import { PushButton } from "./push-button";

export const metadata: Metadata = { title: "Alerts" };

export default async function AlertsPage() {
  const user = await pageUser("/dashboard/alerts");
  const [settings, rules, events, accounts, devices, limits] = await Promise.all([
    getSettings(user.id),
    listRules(user.id),
    recentEvents(user.id, 50),
    listAccounts(user.id),
    listDevices(user.id, false),
    getLimits(user.id),
  ]);
  const tz = settings.timezone;

  const providers = [...new Set(accounts.map((a) => a.provider))].sort();
  const windows = new Map<string, string>([
    ["session", "5-hour session"],
    ["weekly", "Weekly"],
    ["weekly_opus", "Weekly · Opus"],
    ["monthly", "Monthly"],
    ["credits", "Credits"],
  ]);
  for (const l of limits) if (!windows.has(l.window)) windows.set(l.window, windowLabel(l.window, l.label));
  const options: ScopeOptions = {
    providers: providers.map((p) => ({ value: p, label: providerName(p) })),
    accounts: accounts.map((a) => ({ value: a.id, label: `${providerName(a.provider)} · ${accountDisplay(a)}` })),
    devices: devices.map((d) => ({ value: d.id, label: d.name })),
    windows: [...windows.entries()].map(([value, label]) => ({ value, label })),
  };
  const scopeLabel = (scope: string, v: string | null) => {
    if (scope === "all" || !v) return "Everything";
    if (scope === "provider") return providerName(v);
    if (scope === "account") return options.accounts.find((a) => a.value === v)?.label ?? "Unknown account";
    if (scope === "device") return options.devices.find((d) => d.value === v)?.label ?? "Removed machine";
    return v;
  };

  return (
    <>
      <PageHeader eyebrow={`${rules.filter((r) => r.enabled).length} active rule${rules.length === 1 ? "" : "s"}`} title="Alerts" />

      <Panel className="mb-8" title="Browser notifications" right={<span className="font-mono text-xs text-muted">Web Push</span>}>
        <div className="flex flex-col md:flex-row md:items-center justify-between gap-3">
          <p className="text-sm max-w-xl">
            Alerts fire in real time when a machine syncs. Enable push on each browser or phone where you want them;
            email goes to <strong>{user.email}</strong>.
          </p>
          <PushButton enabledInSettings={settings.pushAlerts} />
        </div>
      </Panel>

      <Panel className="mb-8" title="New rule">
        <RuleForm defaults={NEW_RULE} options={options} />
      </Panel>

      <Panel className="mb-8" title={`Rules · ${rules.length}`} flush>
        {rules.length === 0 ? (
          <div className="p-4">
            <EmptyState title="No rules yet">
              Try a monthly real-spend budget, or a plan-limit alert at 80% of your Claude weekly window.
            </EmptyState>
          </div>
        ) : (
          <ul className="divide-y-2 divide-fg">
            {rules.map((r) => {
              const defaults: RuleDefaults = {
                id: r.id,
                kind: r.kind === "limit" ? "limit" : "spend",
                name: r.name,
                scope: r.scope,
                scopeValue: r.scopeValue,
                period: r.period,
                amountUsd: r.amountUsd,
                costBasis: r.costBasis,
                window: r.window,
                thresholdPct: r.thresholdPct,
                channels: r.channels,
                enabled: r.enabled,
              };
              return (
                <li key={r.id} className={`p-4 flex flex-wrap items-center gap-x-5 gap-y-3 ${r.enabled ? "" : "hatch-faint"}`}>
                  <span className={`tag ${r.kind === "spend" ? "tag-solid" : ""}`}>{r.kind}</span>
                  <div className="min-w-0 flex-1">
                    <p className="font-bold truncate">{r.name || "(unnamed)"}</p>
                    <p className="font-mono text-[11px] uppercase tracking-wider text-muted">
                      {r.kind === "spend"
                        ? `${fmtUsd(r.amountUsd)} / ${r.period} · ${r.costBasis === "real" ? "real spend" : "API value"}`
                        : `${r.window ? windowLabel(r.window, "") : "any window"}`}
                      {" · "}
                      {scopeLabel(r.scope, r.scopeValue)} · at {r.thresholdPct.join("/")}% · {r.channels.join("+") || "no channel"}
                    </p>
                  </div>
                  <div className="flex items-center gap-2 flex-wrap">
                    <form action={setRuleEnabled}>
                      <input type="hidden" name="id" value={r.id} />
                      <input type="hidden" name="enabled" value={r.enabled ? "0" : "1"} />
                      <SubmitButton className="btn btn-sm" pendingText="…">
                        {r.enabled ? "Pause" : "Resume"}
                      </SubmitButton>
                    </form>
                    <form action={deleteRule}>
                      <input type="hidden" name="id" value={r.id} />
                      <SubmitButton className="btn btn-sm btn-danger" pendingText="…" confirm={`Delete rule "${r.name}"?`}>
                        Delete
                      </SubmitButton>
                    </form>
                    <EditRule defaults={defaults} options={options} />
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </Panel>

      <Panel title="Recent alerts" flush>
        {events.length === 0 ? (
          <div className="p-4">
            <EmptyState title="Quiet so far">Fired alerts show up here.</EmptyState>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="tbl">
              <thead>
                <tr>
                  <th scope="col">When</th>
                  <th scope="col">Rule</th>
                  <th scope="col" className="r">Threshold</th>
                  <th scope="col">Message</th>
                </tr>
              </thead>
              <tbody>
                {events.map((e) => (
                  <tr key={e.id}>
                    <td className="whitespace-nowrap">{fmtDateTime(e.firedAt, tz)}</td>
                    <td>
                      <span className="font-bold">{e.ruleName || "rule"}</span>{" "}
                      <span className="text-muted text-[11px] uppercase">{e.kind}</span>
                    </td>
                    <td className="r">
                      <span className={`tag ${e.threshold >= 100 ? "tag-solid" : ""}`}>{e.threshold}%</span>
                    </td>
                    <td className="max-w-[520px] truncate" title={e.message}>
                      {e.message || e.periodKey}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </>
  );
}
