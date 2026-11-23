// The dashboard's row-counting rule for usage_hourly, as a reusable SQL subquery.
//
// Per (provider, account_key, local day in tz): billing_api rows count only when that cell
// has no local_log/provider_api rows — a provider can report the same usage both ways, and
// counting both double counts tokens and cost. Hidden accounts are excluded unless
// includeHidden. This is the same rule as getOverview()/getUsageCounts() and the api_equiv
// basis in metrics.ts (est when the account-day has local rows, else billed).
import { sql, type SQL } from "drizzle-orm";
import { localTime, ms } from "./sql";

export type CountedUsageOptions = {
  from: Date;
  to: Date;
  /** Local day boundaries for the billing fallback. */
  timezone: string;
  includeHidden?: boolean;
};

/**
 * `(SELECT …) ` yielding the usage_hourly columns of rows that count, plus `local_day`
 * ('YYYY-MM-DD' in tz) and `acct_hidden`. Use as `FROM ${countedUsage(...)} u`.
 */
export function countedUsage(userId: string, o: CountedUsageOptions): SQL {
  const localDay = localTime(sql`u.hour`, o.timezone, o.from, o.to, "day");
  return sql`(
    WITH base AS (
      SELECT u.*, ${localDay} AS local_day,
             COALESCE(pa_id.hidden, pa_key.hidden, 0) AS acct_hidden
      FROM usage_hourly u
      LEFT JOIN provider_accounts pa_id ON pa_id.id = u.provider_account_id AND pa_id.user_id = u.user_id
      LEFT JOIN provider_accounts pa_key
        ON pa_key.user_id = u.user_id AND pa_key.provider = u.provider AND pa_key.account_key = u.account_key
      WHERE u.user_id = ${userId}
        AND u.hour >= ${ms(o.from)} AND u.hour < ${ms(o.to)}
    ), has_local AS (
      SELECT DISTINCT provider, account_key, local_day FROM base WHERE source <> 'billing_api'
    )
    SELECT b.* FROM base b
    WHERE (${o.includeHidden ? 1 : 0} OR NOT b.acct_hidden)
      AND NOT (b.source = 'billing_api' AND EXISTS (
        SELECT 1 FROM has_local l
        WHERE l.provider = b.provider AND l.account_key = b.account_key AND l.local_day = b.local_day))
  )`;
}
