import { and, desc, eq, gte } from "drizzle-orm";
import { db } from "@/db";
import { limitHistory, limitSnapshots, providerAccounts } from "@/db/schema";
import { limitUsedPercent } from "@/lib/limit-math";

export type LimitItem = {
  id: string;
  provider: string;
  accountKey: string;
  accountId: string | null;
  accountLabel: string;
  planName: string | null;
  hidden: boolean;
  window: string;
  label: string;
  usedPercent: number | null; // derived when possible
  used: number | null;
  limit: number | null;
  unit: string;
  resetsAt: string | null; // ISO
  capturedAt: string; // ISO
};

const WINDOW_ORDER = ["session", "daily", "weekly", "weekly_opus", "weekly_sonnet", "primary", "secondary", "monthly", "credits"];

export function windowLabel(window: string, label: string): string {
  if (label) return label;
  const map: Record<string, string> = {
    session: "5-hour session",
    weekly: "Weekly",
    weekly_opus: "Weekly · Opus",
    weekly_sonnet: "Weekly · Sonnet",
    monthly: "Monthly",
    daily: "Daily",
    credits: "Credits",
    primary: "Primary",
    secondary: "Secondary",
  };
  return map[window] ?? window.replace(/_/g, " ");
}

// Shape-based (see limit-math.ts): balances (used=null, limit=remaining) never get a percent,
// windows with a known total do whatever their unit — the same rule as isBalance() and alerts.
const pct = (usedPercent: number | null, used: number | null, limit: number | null) =>
  limitUsedPercent({ usedPercent, used, limit });

export async function getLimits(userId: string): Promise<LimitItem[]> {
  const rows = await db
    .select({
      s: limitSnapshots,
      label: providerAccounts.label,
      planName: providerAccounts.planName,
      hidden: providerAccounts.hidden,
      accId: providerAccounts.id,
    })
    .from(limitSnapshots)
    .leftJoin(
      providerAccounts,
      and(
        eq(providerAccounts.userId, limitSnapshots.userId),
        eq(providerAccounts.provider, limitSnapshots.provider),
        eq(providerAccounts.accountKey, limitSnapshots.accountKey),
      ),
    )
    .where(eq(limitSnapshots.userId, userId));

  const items = rows.map(({ s, label, planName, hidden, accId }) => ({
    id: s.id,
    provider: s.provider,
    accountKey: s.accountKey,
    accountId: accId ?? s.providerAccountId ?? null,
    accountLabel: label ?? "",
    planName: planName ?? null,
    hidden: hidden ?? false,
    window: s.window,
    label: windowLabel(s.window, s.label),
    usedPercent: pct(s.usedPercent, s.used, s.limit),
    used: s.used,
    limit: s.limit,
    unit: s.unit,
    resetsAt: s.resetsAt ? s.resetsAt.toISOString() : null,
    capturedAt: s.capturedAt.toISOString(),
  }));
  const wo = (w: string) => {
    const i = WINDOW_ORDER.indexOf(w);
    return i === -1 ? 99 : i;
  };
  return items.sort(
    (a, b) =>
      a.provider.localeCompare(b.provider) ||
      a.accountLabel.localeCompare(b.accountLabel) ||
      wo(a.window) - wo(b.window) ||
      a.window.localeCompare(b.window),
  );
}

export type HistoryPoint = { t: number; v: number };

/** Row cap for one history read (newest rows win; ingest appends at most ~6 rows/h per window). */
const HISTORY_ROW_CAP = 20_000;

/** limit_history points per provider|accountKey|window for the last `days` days, oldest first. */
export async function getLimitHistory(userId: string, days = 7): Promise<Map<string, HistoryPoint[]>> {
  const since = new Date(Date.now() - days * 86_400_000);
  const rows = await db
    .select({
      provider: limitHistory.provider,
      accountKey: limitHistory.accountKey,
      window: limitHistory.window,
      usedPercent: limitHistory.usedPercent,
      used: limitHistory.used,
      limit: limitHistory.limit,
      unit: limitHistory.unit,
      capturedAt: limitHistory.capturedAt,
    })
    .from(limitHistory)
    .where(and(eq(limitHistory.userId, userId), gte(limitHistory.capturedAt, since)))
    // Newest first so the cap drops the oldest points, not the latest ones; reversed below.
    .orderBy(desc(limitHistory.capturedAt))
    .limit(HISTORY_ROW_CAP);
  const out = new Map<string, HistoryPoint[]>();
  for (const r of rows.reverse()) {
    // Percent windows → %, balances (used=null, limit=remaining) → remaining, credits → used.
    const v =
      pct(r.usedPercent, r.used, r.limit) ??
      (r.used == null && r.limit != null ? r.limit : r.unit === "credits" ? r.used : null);
    if (v == null) continue;
    const k = limitKey(r.provider, r.accountKey, r.window);
    let a = out.get(k);
    if (!a) out.set(k, (a = []));
    a.push({ t: r.capturedAt.getTime(), v });
  }
  return out;
}

export function limitKey(provider: string, accountKey: string, window: string) {
  return `${provider}|${accountKey}|${window}`;
}
