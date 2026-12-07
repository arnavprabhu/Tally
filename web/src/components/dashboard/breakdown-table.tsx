import { ShareBar } from "@/components/charts/meter";
import { seriesFill, Swatch } from "@/components/charts/patterns";
import { fmtInt, fmtTokens, fmtUsd } from "@/lib/data/format";
import type { BreakdownRow } from "@/lib/data/overview";
import { EmptyState } from "./ui";

export function BreakdownTable({
  rows,
  nameHeader,
  showReal = false,
  max = 10,
}: {
  rows: BreakdownRow[];
  nameHeader: string;
  showReal?: boolean;
  max?: number;
}) {
  if (!rows.length) return <div className="p-4"><EmptyState title="Nothing yet" /></div>;
  const shown = rows.slice(0, max);
  const rest = rows.slice(max);
  const restAgg = rest.reduce(
    (a, r) => ({
      api: a.api + r.apiUsd,
      real: a.real + (r.realUsd ?? 0),
      tokens: a.tokens + r.tokens,
      req: a.req + r.requests,
      share: a.share + r.share,
    }),
    { api: 0, real: 0, tokens: 0, req: 0, share: 0 },
  );
  return (
    <div className="overflow-x-auto">
      <table className="tbl">
        <thead>
          <tr>
            <th scope="col">{nameHeader}</th>
            {showReal && <th scope="col" className="r">Real</th>}
            <th scope="col" className="r">API value</th>
            <th scope="col" className="r">Tokens</th>
            <th scope="col" className="r hidden sm:table-cell">Reqs</th>
            <th scope="col" className="w-[150px]">Share</th>
          </tr>
        </thead>
        <tbody>
          {shown.map((r) => (
            <tr key={r.key}>
              <td className="max-w-[260px]">
                <div className="flex items-center gap-2 min-w-0">
                  {(r.seriesIndex != null || r.color) && <Swatch index={r.seriesIndex ?? 0} size={12} color={r.color} />}
                  <div className="min-w-0">
                    <div className="truncate font-bold" title={r.label}>{r.label}</div>
                    {r.sub && <div className="truncate text-[11px] text-muted uppercase tracking-wider">{r.sub}</div>}
                  </div>
                </div>
              </td>
              {showReal && <td className="r font-bold">{fmtUsd(r.realUsd)}</td>}
              <td className="r">{fmtUsd(r.apiUsd)}</td>
              <td className="r">{fmtTokens(r.tokens)}</td>
              <td className="r hidden sm:table-cell">{fmtInt(r.requests)}</td>
              <td>
                <ShareBar share={r.share} fill={r.color ?? (r.seriesIndex != null ? seriesFill(r.seriesIndex) : undefined)} />
              </td>
            </tr>
          ))}
          {rest.length > 0 && (
            <tr>
              <td className="text-muted">+ {rest.length} more</td>
              {showReal && <td className="r text-muted">{fmtUsd(restAgg.real)}</td>}
              <td className="r text-muted">{fmtUsd(restAgg.api)}</td>
              <td className="r text-muted">{fmtTokens(restAgg.tokens)}</td>
              <td className="r text-muted hidden sm:table-cell">{fmtInt(restAgg.req)}</td>
              <td>
                <ShareBar share={restAgg.share} fill="url(#tp-dots)" />
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}
