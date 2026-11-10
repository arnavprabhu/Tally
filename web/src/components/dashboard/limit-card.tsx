import { Meter } from "@/components/charts/meter";
import { Countdown } from "@/components/countdown";
import { fmtInt, fmtUsd, providerName } from "@/lib/data/format";
import type { LimitItem } from "@/lib/data/limits";
import { isBalanceShape } from "@/lib/limit-math";

/** `used=null` + `limit` set means "balance left" (no known total). Same rule as getLimits()/alerts. */
export function isBalance(l: LimitItem): boolean {
  return isBalanceShape(l);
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

export type LimitGroup = {
  key: string;
  provider: string;
  accountLabel: string;
  planName: string | null;
  items: LimitItem[];
};

/** Group limit windows by provider + account, keeping first-seen order. */
export function groupLimits(limits: LimitItem[]): LimitGroup[] {
  const groups = new Map<string, LimitGroup>();
  for (const l of limits) {
    const key = `${l.provider}\u0000${l.accountKey}`;
    let g = groups.get(key);
    if (!g) {
      g = { key, provider: l.provider, accountLabel: l.accountLabel, planName: l.planName, items: [] };
      groups.set(key, g);
    }
    if (!g.planName && l.planName) g.planName = l.planName;
    g.items.push(l);
  }
  return [...groups.values()];
}

/** One limit window inside a provider card. */
function LimitRow({ l }: { l: LimitItem }) {
  const p = l.usedPercent;
  return (
    <div className="px-4 py-3 grid grid-cols-[minmax(0,1fr)] gap-2 min-w-0">
      <div className="flex items-baseline justify-between gap-3">
        <p className="label truncate min-w-0" title={l.label}>{l.label}</p>
        {isBalance(l) ? (
          <span className="font-mono text-xl font-extrabold leading-none tabular-nums">{money(l, l.limit)}</span>
        ) : (
          <span
            className={`font-mono text-2xl font-extrabold leading-none tabular-nums ${p != null && p >= 100 ? "hl-danger px-1" : ""}`}
          >
            {p != null ? Math.round(p) : "—"}
            <span className="text-sm">{p != null ? "%" : ""}</span>
          </span>
        )}
      </div>
      <Meter percent={p} size="sm" label={`${providerName(l.provider)} ${l.label} used`} />
      <div className="flex justify-between gap-2 font-mono text-[11px] uppercase tracking-wider">
        <span className="text-muted">
          {isBalance(l) ? "Balance" : limitValueText(l) || (l.resetsAt ? "Resets" : "No reset")}
        </span>
        {l.resetsAt && <Countdown to={l.resetsAt} />}
      </div>
    </div>
  );
}

/** Card for one provider account: header + every limit window it reports. */
export function LimitGroupCard({ g }: { g: LimitGroup }) {
  const hot = g.items.some((l) => l.usedPercent != null && l.usedPercent >= 80);
  return (
    <div
      className={`bg-bg grid grid-cols-[minmax(0,1fr)] content-start min-w-0 ${hot ? "outline-[3px] outline-accent -outline-offset-[5px] outline-dashed" : ""}`}
    >
      <div className="px-4 pt-4 pb-3 border-b-2 border-fg flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="h-section text-lg truncate">{providerName(g.provider)}</p>
          <p className="text-[11px] font-mono text-muted truncate">
            {g.accountLabel || "default account"}
            {g.planName ? ` · ${g.planName}` : ""}
          </p>
        </div>
        <span className="tag tag-muted shrink-0">
          {g.items.length} limit{g.items.length === 1 ? "" : "s"}
        </span>
      </div>
      <div className="divide-y divide-[var(--grid)]">
        {g.items.map((l) => (
          <LimitRow key={l.id} l={l} />
        ))}
      </div>
    </div>
  );
}
