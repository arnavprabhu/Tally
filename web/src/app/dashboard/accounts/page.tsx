import type { Metadata } from "next";
import { pageUser } from "@/lib/data/auth";
import { getSpendByAccount } from "@/lib/server/metrics";
import { getTimezone, listAccounts } from "@/lib/data/common";
import { fmtUsd, providerName } from "@/lib/data/format";
import { resolvePeriod } from "@/lib/data/period";
import { SubmitButton } from "@/components/submit-button";
import { EmptyState, PageHeader } from "@/components/dashboard/ui";
import { saveAccount, toggleHidden } from "./actions";

export const metadata: Metadata = { title: "Accounts" };

const MODES = [
  { v: "subscription", l: "Subscription" },
  { v: "api", l: "API (pay per use)" },
  { v: "free", l: "Free" },
  { v: "unknown", l: "Unknown" },
];

export default async function AccountsPage() {
  const user = await pageUser("/dashboard/accounts");
  const tz = await getTimezone(user.id);
  const period = resolvePeriod({ p: "month" }, tz, new Date());
  const [accounts, spend] = await Promise.all([
    listAccounts(user.id),
    getSpendByAccount(user.id, { from: period.from, to: period.to, timezone: tz, includeHidden: true }),
  ]);
  const spendBy = new Map(spend.map((s) => [`${s.provider}\u0000${s.accountKey}`, s]));
  const groups = new Map<string, typeof accounts>();
  for (const a of accounts) {
    const g = groups.get(a.provider) ?? [];
    g.push(a);
    groups.set(a.provider, g);
  }

  return (
    <>
      <PageHeader eyebrow={`${accounts.length} provider account${accounts.length === 1 ? "" : "s"}`} title="Accounts" />
      <p className="max-w-3xl mb-8 text-[15px]">
        Accounts are detected by the agent. Set the plan price so <strong>real spend</strong> is right: subscriptions
        are prorated per day (price × 12 ÷ 365); API accounts use billed dollars when available, else the API-equivalent
        estimate. Your edits are never overwritten by the agent. Hidden accounts are left out of the dashboard.
      </p>

      {accounts.length === 0 ? (
        <EmptyState title="No accounts yet">Accounts show up after a machine syncs for the first time.</EmptyState>
      ) : (
        <div className="grid gap-8">
          {[...groups.entries()].map(([provider, list]) => (
            <section key={provider} className="panel">
              <div className="panel-head">
                <h2 className="label">{providerName(provider)}</h2>
                <span className="font-mono text-xs text-muted">{list.length} account{list.length === 1 ? "" : "s"}</span>
              </div>
              <div className="divide-y-2 divide-fg">
                {list.map((a) => {
                  const s = spendBy.get(`${a.provider}\u0000${a.accountKey}`);
                  return (
                    <div key={a.id} className={`p-4 ${a.hidden ? "hatch-faint" : ""}`}>
                      <form action={saveAccount} className="grid gap-3 md:grid-cols-[1.4fr_1fr_1fr_0.8fr] xl:grid-cols-[1.6fr_1fr_1fr_0.7fr_auto_auto] items-end">
                        <input type="hidden" name="id" value={a.id} />
                        {/* Rendered values: the action only saves fields the user changed. */}
                        <input type="hidden" name="orig_label" value={a.label} />
                        <input type="hidden" name="orig_plan_name" value={a.planName ?? ""} />
                        <input type="hidden" name="orig_billing_mode" value={a.billingMode} />
                        <input type="hidden" name="orig_plan_monthly_usd" value={a.planMonthlyUsd ?? ""} />
                        <label className="grid gap-1 min-w-0">
                          <span className="label text-muted">Label</span>
                          <input name="label" defaultValue={a.label} maxLength={120} className="input input-sm font-bold" placeholder="e.g. work@acme.com" />
                        </label>
                        <label className="grid gap-1">
                          <span className="label text-muted">Plan</span>
                          <input name="plan_name" defaultValue={a.planName ?? ""} maxLength={80} className="input input-sm" placeholder="Pro, Max 20x…" />
                        </label>
                        <label className="grid gap-1">
                          <span className="label text-muted">Billing mode</span>
                          <select name="billing_mode" defaultValue={a.billingMode} className="select select-sm">
                            {MODES.map((m) => (
                              <option key={m.v} value={m.v}>
                                {m.l}
                              </option>
                            ))}
                          </select>
                        </label>
                        <label className="grid gap-1">
                          <span className="label text-muted">$ / month</span>
                          <input
                            name="plan_monthly_usd"
                            type="number"
                            min="0"
                            step="0.01"
                            inputMode="decimal"
                            defaultValue={a.planMonthlyUsd ?? ""}
                            className="input input-sm text-right"
                            placeholder="0.00"
                          />
                        </label>
                        <label className="flex items-center gap-2 h-8 cursor-pointer">
                          <input type="checkbox" name="hidden" defaultChecked={a.hidden} className="check" />
                          <span className="label">Hide</span>
                        </label>
                        <SubmitButton className="btn btn-sm btn-primary">Save</SubmitButton>
                      </form>
                      <div className="mt-3 flex flex-wrap gap-x-5 gap-y-1 font-mono text-[11px] uppercase tracking-wider text-muted">
                        <span>key {a.accountKey ? a.accountKey.slice(0, 12) : "(default)"}</span>
                        <span>
                          this month: real <strong className="text-fg">{fmtUsd(s?.realUsd ?? 0)}</strong> · api value{" "}
                          <strong className="text-fg">{fmtUsd(s?.apiEquivUsd ?? 0)}</strong>
                        </span>
                        {a.userEdited && <span className="tag tag-muted !text-[9.5px]">edited</span>}
                        {a.hidden && (
                          <form action={toggleHidden} className="inline">
                            <input type="hidden" name="id" value={a.id} />
                            <input type="hidden" name="hidden" value="0" />
                            <button type="submit" className="link uppercase">
                              Unhide
                            </button>
                          </form>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>
          ))}
        </div>
      )}
    </>
  );
}
