import type { ProviderDoc } from "@/lib/data/provider-docs";

const LABELS: [keyof ProviderDoc["tracks"], string][] = [
  ["tokens", "Tokens"],
  ["spend", "Spend"],
  ["limits", "Limits"],
  ["credits", "Credits"],
];

/** Small tag row: what Tally reports for a provider. */
export function TrackTags({ p }: { p: ProviderDoc }) {
  const on = LABELS.filter(([k]) => p.tracks[k]);
  if (!on.length) return null;
  return (
    <span className="flex flex-wrap gap-1.5">
      {on.map(([k, label]) => (
        <span key={k} className="tag">
          {label}
        </span>
      ))}
    </span>
  );
}
