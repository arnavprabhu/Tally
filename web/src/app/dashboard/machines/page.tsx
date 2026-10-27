import type { Metadata } from "next";
import { pageUser } from "@/lib/data/auth";
import { sql } from "drizzle-orm";
import { queryRows, num } from "@/lib/server/db-util";
import { getTimezone, listDevices } from "@/lib/data/common";
import { fmtDate, fmtDateTime, fmtRelative, fmtTokens, fmtUsd, osName } from "@/lib/data/format";
import { InstallSteps } from "@/components/install-steps";
import { nowMs } from "@/lib/data/period";
import { SubmitButton } from "@/components/submit-button";
import { EmptyState, PageHeader, Panel } from "@/components/dashboard/ui";
import { deleteDevice, renameDevice, revokeDevice } from "./actions";

export const metadata: Metadata = { title: "Machines" };

export default async function MachinesPage() {
  const user = await pageUser("/dashboard/machines");
  const [tz, list, usage] = await Promise.all([
    getTimezone(user.id),
    listDevices(user.id),
    queryRows<{ device_id: string; cost: string; tokens: string }>(sql`
      SELECT device_id::text AS device_id, sum(cost_usd) FILTER (WHERE source <> 'billing_api') AS cost,
             sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens + reasoning_tokens) AS tokens
      FROM usage_hourly WHERE user_id = ${user.id} AND hour >= now() - interval '30 days'
      GROUP BY 1`),
  ]);
  const now = nowMs();
  const u = new Map(usage.map((r) => [r.device_id, r]));
  const active = list.filter((d) => !d.revokedAt);
  const revoked = list.filter((d) => d.revokedAt);
  const stale = (d: (typeof list)[number]) => !d.lastSeenAt || now - d.lastSeenAt.getTime() > 3 * 3600_000;

  return (
    <>
      <PageHeader eyebrow={`${active.length} active · ${revoked.length} revoked`} title="Machines">
        <a href="#add" className="btn btn-primary">
          + Add a machine
        </a>
      </PageHeader>

      <Panel title="Connected machines" flush className="mb-8">
        {active.length === 0 ? (
          <div className="p-4">
            <EmptyState title="No machines connected">Install the agent below and run <code className="kbd">tally login</code>.</EmptyState>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="tbl">
              <thead>
                <tr>
                  <th scope="col">Name</th>
                  <th scope="col">Status</th>
                  <th scope="col">Last seen</th>
                  <th scope="col">System</th>
                  <th scope="col">Agent</th>
                  <th scope="col" className="r">30d value</th>
                  <th scope="col" className="r">30d tokens</th>
                  <th scope="col" className="r">Actions</th>
                </tr>
              </thead>
              <tbody>
                {active.map((d) => {
                  const st = stale(d);
                  const usage = u.get(d.id);
                  return (
                    <tr key={d.id}>
                      <td className="min-w-[230px]">
                        <form action={renameDevice} className="flex gap-2 items-center">
                          <input type="hidden" name="id" value={d.id} />
                          <label className="sr-only" htmlFor={`name-${d.id}`}>
                            Name for {d.hostname}
                          </label>
                          <input
                            id={`name-${d.id}`}
                            name="name"
                            defaultValue={d.name}
                            maxLength={64}
                            className="input input-sm font-bold max-w-[200px]"
                          />
                          <SubmitButton className="btn btn-sm" pendingText="…">
                            Save
                          </SubmitButton>
                        </form>
                        {d.hostname && d.hostname !== d.name && (
                          <div className="text-[11px] text-muted mt-1">{d.hostname}</div>
                        )}
                      </td>
                      <td>
                        <span className={`tag ${st ? "tag-muted" : "tag-solid"}`}>
                          <span aria-hidden="true" className={st ? "" : "text-ok"}>{st ? "○" : "●"}</span>
                          {st ? "Idle" : "Online"}
                        </span>
                      </td>
                      <td title={fmtDateTime(d.lastSeenAt, tz)}>{fmtRelative(d.lastSeenAt, now)}</td>
                      <td>
                        {osName(d.os)} <span className="text-muted">{d.arch}</span>
                      </td>
                      <td>{d.agentVersion ? `v${d.agentVersion}` : "—"}</td>
                      <td className="r">{fmtUsd(num(usage?.cost))}</td>
                      <td className="r">{fmtTokens(num(usage?.tokens))}</td>
                      <td className="r">
                        <form action={revokeDevice}>
                          <input type="hidden" name="id" value={d.id} />
                          <SubmitButton
                            className="btn btn-sm"
                            pendingText="Revoking…"
                            confirm={`Revoke ${d.name}? Its token stops working immediately. Usage history is kept.`}
                          >
                            Revoke
                          </SubmitButton>
                        </form>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      <section id="add" className="panel mb-8 scroll-mt-6">
        <div className="panel-head inv">
          <h2 className="label">Add a machine</h2>
          <span className="font-mono text-xs">macOS · Linux</span>
        </div>
        <div className="grid lg:grid-cols-[1.3fr_1fr]">
          <div className="p-4 sm:p-6 lg:border-r-2 border-b-2 lg:border-b-0 border-fg">
            <InstallSteps />
          </div>
          <div className="p-4 sm:p-6 text-sm grid gap-3 content-start">
            <p>
              <strong>tally login</strong> opens this site and shows a code. Approve it and the machine appears above.
            </p>
            <p className="text-muted">
              Headless server? Run <code className="kbd">tally login</code> over SSH and open the printed link on any
              device where you&apos;re signed in.
            </p>
            <p className="text-muted">
              The agent keeps API keys on the machine (<code>~/.config/tally/config.json</code>, mode 0600) and uploads
              only hourly totals.
            </p>
          </div>
        </div>
      </section>

      {revoked.length > 0 && (
        <Panel title="Revoked" flush>
          <div className="overflow-x-auto">
            <table className="tbl">
              <thead>
                <tr>
                  <th scope="col">Name</th>
                  <th scope="col">Revoked</th>
                  <th scope="col">Added</th>
                  <th scope="col" className="r">Actions</th>
                </tr>
              </thead>
              <tbody>
                {revoked.map((d) => (
                  <tr key={d.id} className="text-muted">
                    <td className="line-through decoration-2">{d.name}</td>
                    <td>{fmtDate(d.revokedAt, tz)}</td>
                    <td>{fmtDate(d.createdAt, tz)}</td>
                    <td className="r">
                      <form action={deleteDevice}>
                        <input type="hidden" name="id" value={d.id} />
                        <SubmitButton
                          className="btn btn-sm"
                          pendingText="Deleting…"
                          confirm={`Permanently delete ${d.name} and all of its usage history?`}
                        >
                          Delete data
                        </SubmitButton>
                      </form>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Panel>
      )}
    </>
  );
}
