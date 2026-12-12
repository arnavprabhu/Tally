// The dashboard's row-counting rule for usage_hourly, as a reusable SQL subquery.
//
// Per (provider, account_key, local day in tz): billing_api rows count only when that cell
// has no local_log/provider_api rows — a provider can report the same usage both ways, and
// counting both double counts tokens and cost. Hidden accounts are excluded unless
// includeHidden. This is the same rule as getOverview()/getUsageCounts() and the api_equiv
// basis in metrics.ts (est when the account-day has local rows, else billed).
import { sql, type SQL } from "drizzle-orm";

export type CountedUsageOptions = {
  from: Date;
  to: Date;
  /** Local day boundaries for the billing fallback. */
  timezone: string;
  includeHidden?: boolean;
};

/**
 * `(SELECT …) ` yielding the usage_hourly columns of rows that count, plus `local_day` (date in
 * tz), `acct_hidden` and `acct_billing` (the account's billing mode). Use as `FROM ${countedUsage(...)} u`.
 */
export function countedUsage(userId: string, o: CountedUsageOptions): SQL {
  return sql`(
    WITH base AS (
      SELECT u.*, (u.hour AT TIME ZONE ${o.timezone})::date AS local_day,
             COALESCE(pa_id.hidden, pa_key.hidden, false) AS acct_hidden,
             COALESCE(pa_id.billing_mode, pa_key.billing_mode, 'unknown') AS acct_billing
      FROM usage_hourly u
      LEFT JOIN provider_accounts pa_id ON pa_id.id = u.provider_account_id AND pa_id.user_id = u.user_id
      LEFT JOIN provider_accounts pa_key
        ON pa_key.user_id = u.user_id AND pa_key.provider = u.provider AND pa_key.account_key = u.account_key
      WHERE u.user_id = ${userId}
        AND u.hour >= ${o.from.toISOString()}::timestamptz AND u.hour < ${o.to.toISOString()}::timestamptz
    ), has_local AS (
      SELECT DISTINCT provider, account_key, local_day FROM base WHERE source <> 'billing_api'
    )
    SELECT b.* FROM base b
    WHERE (${Boolean(o.includeHidden)} OR NOT b.acct_hidden)
      AND NOT (b.source = 'billing_api' AND EXISTS (
        SELECT 1 FROM has_local l
        WHERE l.provider = b.provider AND l.account_key = b.account_key AND l.local_day = b.local_day))
  )`;
}
