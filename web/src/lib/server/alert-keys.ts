// Pure helpers for alert period keys (no DB), shared by alert evaluation.

/** Max drift between two reports of the same window's reset time that still count as one window. */
export const RESET_TOLERANCE_MS = 30 * 60_000;

/**
 * Period key for a limit window: `${prefix}@${reset}`.
 *
 * Sources report "resets in N s", so the same window's reset time jitters by seconds to
 * minutes between snapshots. Any fixed rounding (to the nearest hour, or flooring) has a
 * boundary where that jitter flips the key and re-fires every threshold for a window that
 * has not reset (10:29:59 → 10:00, 10:30:01 → 11:00). Instead the key is anchored to the window: if an existing key for the same
 * provider/account/window prefix has a reset within RESET_TOLERANCE_MS, reuse it; otherwise
 * mint a new one from the reset time floored to the minute. Consecutive resets of one window
 * are at least a window length apart (shortest real window: the 5-hour session), far more
 * than the tolerance, so a key can never leak into the next window. Keys written by the old
 * hour-rounding scheme (±30 min of the true reset) are matched too, so nothing re-fires.
 */
export function limitResetKey(
  prefix: string,
  resets: Date | null,
  fallbackDay: string,
  existingKeys: Iterable<string>,
): string {
  if (!resets) return `${prefix}@${fallbackDay}`;
  const at = resets.getTime();
  let best: { key: string; d: number } | null = null;
  for (const key of existingKeys) {
    if (!key.startsWith(`${prefix}@`)) continue;
    const suffix = key.slice(prefix.length + 1);
    if (!suffix.includes("T")) continue;
    const t = Date.parse(suffix);
    if (Number.isNaN(t)) continue;
    const d = Math.abs(t - at);
    if (d <= RESET_TOLERANCE_MS && (!best || d < best.d)) best = { key, d };
  }
  if (best) return best.key;
  return `${prefix}@${new Date(Math.floor(at / 60_000) * 60_000).toISOString()}`;
}
