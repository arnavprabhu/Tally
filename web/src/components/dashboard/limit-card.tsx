import { Meter } from "@/components/charts/meter";
import { Countdown } from "@/components/countdown";
import { fmtInt, fmtUsd, providerName } from "@/lib/data/format";
import type { LimitItem } from "@/lib/data/limits";

/** `used=null` + `limit` set means "balance left" (no known total). */
export function isBalance(l: LimitItem): boolean {
  return l.usedPercent == null && l.used == null && l.limit != null;
}

function money(l: LimitItem, n: number | null) {
  return l.unit === "usd" ? fmtUsd(n) : `${fmtInt(n)} ${l.unit === "credits" ? "cr" : l.unit === "requests" ? "req" : l.unit === "tokens" ? "tok" : ""}`.trim();
}

export function limitValueText(l: LimitItem): string {
  if (isBalance(l)) return `${money(l, l.limit)} left`;
  if (l.unit === "usd" && (l.used != null || l.limit != null))
    return `${fmtUsd(l.used)}${l.limit != null ? ` / ${fmtUsd(l.limit)}` : ""}`;
  if (l.unit === "credits" && l.used != null) return `${fmtInt(l.used)}${l.limit != null ? ` / ${fmtInt(l.limit)}` : ""} cr`;
  if ((l.unit === "requests" || l.unit === "tokens") && l.used != null)
    return `${fmtInt(l.used)}${l.limit != null ? ` / ${fmtInt(l.limit)}` : ""} ${l.unit === "requests" ? "req" : "tok"}`;
  return "";
}

/** Compact card for one limit window. */
export function LimitCard({ l, showAccount = true }: { l: LimitItem; showAccount?: boolean }) {
  const p = l.usedPercent;
  const hot = p != null && p >= 80;
  return (
    <div className={`bg-bg p-4 grid gap-3 content-start ${hot ? "outline-[3px] outline-accent -outline-offset-[5px] outline-dashed" : ""}`}>
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="label truncate">
            {providerName(l.provider)} · {l.label}
          </p>
          {showAccount && (
            <p className="text-[11px] font-mono text-muted truncate">
              {l.accountLabel || "default account"}
              {l.planName ? ` · ${l.planName}` : ""}
            </p>
          )}
        </div>
        {isBalance(l) ? (
          <span className="font-mono text-2xl font-extrabold leading-none tabular-nums">{money(l, l.limit)}</span>
        ) : (
          <span className={`font-mono text-3xl font-extrabold leading-none tabular-nums ${p != null && p >= 100 ? "hl-danger px-1" : ""}`}>
            {p != null ? Math.round(p) : "—"}
            <span className="text-base">{p != null ? "%" : ""}</span>
          </span>
        )}
      </div>
      <Meter percent={p} label={`${providerName(l.provider)} ${l.label} used`} />
      <div className="flex justify-between gap-2 font-mono text-[11px] uppercase tracking-wider">
        <span className="text-muted">{isBalance(l) ? "Balance" : limitValueText(l) || (l.resetsAt ? "Resets" : "No reset")}</span>
        {l.resetsAt && <Countdown to={l.resetsAt} />}
      </div>
    </div>
  );
}
