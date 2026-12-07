import type { Metadata } from "next";
import { pageUser } from "@/lib/data/auth";
import { getSettings } from "@/lib/data/common";
import { addDays, localDay } from "@/lib/data/period";
import { PageHeader, Panel } from "@/components/dashboard/ui";
import { SettingsForm } from "./settings-form";

export const metadata: Metadata = { title: "Settings" };

function allZones(): string[] {
  try {
    const z = Intl.supportedValuesOf("timeZone");
    return z.includes("UTC") ? z : ["UTC", ...z];
  } catch {
    return ["UTC"];
  }
}

export default async function SettingsPage() {
  const user = await pageUser("/dashboard/settings");
  const s = await getSettings(user.id);
  const today = localDay(new Date(), s.timezone);
  const zones = allZones();
  if (!zones.includes(s.timezone)) zones.unshift(s.timezone);

  return (
    <>
      <PageHeader eyebrow={user.email} title="Settings" />
      <div className="grid xl:grid-cols-2 gap-8 items-start">
        <Panel title="Preferences">
          <SettingsForm
            zones={zones}
            timezone={s.timezone}
            hasSettings={s.exists}
            emailAlerts={s.emailAlerts}
            pushAlerts={s.pushAlerts}
            weeklySummary={s.weeklySummary}
          />
        </Panel>

        <div className="grid gap-8">
          <Panel title="Export">
            <form method="get" action="/api/export.csv" className="grid sm:grid-cols-[1fr_1fr_auto] gap-3 items-end">
              <label className="grid gap-1">
                <span className="label text-muted">From</span>
                <input type="date" name="from" defaultValue={addDays(today, -29)} className="input input-sm" required />
              </label>
              <label className="grid gap-1">
                <span className="label text-muted">To</span>
                <input type="date" name="to" defaultValue={today} className="input input-sm" required />
              </label>
              <button type="submit" className="btn btn-sm btn-primary">
                ↓ Export CSV
              </button>
            </form>
            <p className="text-xs text-muted mt-3">Hourly usage rows with provider, account, model, project and machine labels.</p>
          </Panel>

          <Panel title="Owner">
            <div>
              <p className="font-bold">{user.name || user.email}</p>
              <p className="font-mono text-xs text-muted">
                {user.email} · single-user mode · no sign-in
              </p>
            </div>
          </Panel>
        </div>
      </div>
    </>
  );
}
