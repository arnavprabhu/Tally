import type { Metadata } from "next";
import { pageUser } from "@/lib/data/auth";
import { getLimitHistory, getLimits, limitKey } from "@/lib/data/limits";
import { fmtRelative, providerName } from "@/lib/data/format";
import { nowMs } from "@/lib/data/period";
import { Meter } from "@/components/charts/meter";
import { StepSparkline } from "@/components/charts/step-sparkline";
import { Countdown } from "@/components/countdown";
import { isBalance, limitValueText } from "@/components/dashboard/limit-card";
import { EmptyState, PageHeader } from "@/components/dashboard/ui";

export const metadata: Metadata = { title: "Limits" };

export default async function LimitsPage() {
  const user = await pageUser("/dashboard/limits");
  const [limits, history] = await Promise.all([getLimits(user.id), getLimitHistory(user.id, 7)]);
  const now = nowMs();
  const from = now - 7 * 86_400_000;

  const groups = new Map<string, typeof limits>();
  for (const l of limits) {
    const k = `${l.provider}\u0000${l.accountKey}`;
    const g = groups.get(k) ?? [];
    g.push(l);
    groups.set(k, g);
  }
  const hot = limits.filter((l) => !l.hidden && (l.usedPercent ?? 0) >= 80).length;

  return (
    <>
      <PageHeader
        eyebrow={`${limits.length} window${limits.length === 1 ? "" : "s"} · ${hot} above 80%`}
        title="Plan limits"
      />
      {limits.length === 0 ? (
        <EmptyState title="No limit data yet">
          Plan windows (Claude 5-hour &amp; weekly, Codex, Cursor monthly, API credit balances) appear once a provider
          reports them.
        </EmptyState>
      ) : (
        <div className="grid gap-8">
          {[...groups.values()].map((list) => {
            const first = list[0];
            return (
              <section key={`${first.provider}-${first.accountKey}`} className={`panel ${first.hidden ? "opacity-60" : ""}`}>
                <div className="panel-head">
                  <h2 className="label">
                    {providerName(first.provider)}
                    <span className="text-muted font-normal normal-case tracking-normal ml-2">
                      {first.accountLabel || "default account"}
                      {first.planName ? ` · ${first.planName}` : ""}
                    </span>
                  </h2>
                  {first.hidden && <span className="tag tag-muted">hidden</span>}
                </div>
                <div className="overflow-x-auto">
                  <table className="tbl table-fixed min-w-[780px]">
                    <colgroup>
                      <col className="w-[18%]" />
                      <col className="w-[12%]" />
                      <col className="w-[24%]" />
                      <col className="w-[14%]" />
                      <col className="w-[22%]" />
                      <col className="w-[10%]" />
                    </colgroup>
                    <thead>
                      <tr>
                        <th scope="col">Window</th>
                        <th scope="col" className="r">Used</th>
                        <th scope="col">Meter</th>
                        <th scope="col">Resets in</th>
                        <th scope="col">7-day history</th>
                        <th scope="col" className="r">Updated</th>
                      </tr>
                    </thead>
                    <tbody>
                      {list.map((l) => {
                        const pts = history.get(limitKey(l.provider, l.accountKey, l.window)) ?? [];
                        const isPct = l.usedPercent != null;
                        return (
                          <tr key={l.id}>
                            <td>
                              <div className="font-bold uppercase">{l.label}</div>
                              <div className="text-[11px] text-muted">{l.window}</div>
                            </td>
                            <td className="r">
                              <div className="text-2xl font-extrabold tabular-nums leading-none">
                                {isPct ? `${Math.round(l.usedPercent!)}%` : isBalance(l) ? limitValueText(l).replace(/ left$/, "") : "—"}
                              </div>
                              <div className="text-[11px] text-muted">{isBalance(l) ? "balance left" : limitValueText(l)}</div>
                            </td>
                            <td>
                              <Meter percent={l.usedPercent} label={`${l.label} used`} />
                            </td>
                            <td className="whitespace-nowrap">
                              {l.resetsAt ? <Countdown to={l.resetsAt} /> : <span className="text-muted">—</span>}
                            </td>
                            <td>
                              <StepSparkline
                                points={pts}
                                from={from}
                                to={now}
                                max={isPct ? 100 : Math.max(1, ...pts.map((p) => p.v))}
                                label={`${l.label} history`}
                              />
                            </td>
                            <td className="r text-muted whitespace-nowrap">{fmtRelative(l.capturedAt, now)}</td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              </section>
            );
          })}
        </div>
      )}
    </>
  );
}
