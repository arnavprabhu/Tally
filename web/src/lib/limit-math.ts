// Shared limit-snapshot interpretation (dashboard cards, limits table, history, alerts).
//
// Agent convention (agent/internal/providers/*kit): quota windows carry used_percent and/or
// used + limit (an absolute total); pure balances carry used = null and limit = remaining
// balance with no known total. The shape, not the unit, tells them apart: a usd or credits
// window with a known total is a real fraction, a balance never is.

export type LimitShape = {
  usedPercent: number | null;
  used: number | null;
  limit: number | null;
};

/** `used=null` + `limit` set means "balance left" (no known total), whatever the unit. */
export function isBalanceShape(l: LimitShape): boolean {
  return l.usedPercent == null && l.used == null && l.limit != null;
}

/** Percent used: the reported value, else used/limit when both are known; null for balances. */
export function limitUsedPercent(l: LimitShape): number | null {
  if (l.usedPercent != null && Number.isFinite(l.usedPercent)) return l.usedPercent;
  if (isBalanceShape(l)) return null;
  if (l.used != null && l.limit != null && Number.isFinite(l.used) && l.limit > 0) return (l.used / l.limit) * 100;
  return null;
}
