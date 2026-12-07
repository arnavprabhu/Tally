/**
 * Chart series colors: the categorical --s0…--s9 palette from globals.css (lead
 * series = the signal accent), tuned per theme. Series are always named by the legend
 * and hover tooltip, so color is never the only cue.
 *
 * <PatternDefs/> (rendered once in the root layout) keeps a few textures for
 * non-series fills (sparkline area, "+ N more" share bar). Patterns use currentColor +
 * var(--bg) so they flip with the theme.
 */

const BG = { fill: "var(--bg)" } as const;

export const SERIES_COUNT = 10;

export function seriesFill(i: number, color?: string | null): string {
  if (color) return color;
  return `var(--s${((i % SERIES_COUNT) + SERIES_COUNT) % SERIES_COUNT})`;
}

export function PatternDefs() {
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      width="0"
      height="0"
      style={{ position: "absolute", width: 0, height: 0, overflow: "hidden", color: "var(--fg)" }}
    >
      <defs>
        <pattern id="tp-diag" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <rect width="6" height="6" style={BG} />
          <line x1="0" y1="0" x2="0" y2="6" stroke="currentColor" strokeWidth="2.4" />
        </pattern>
        <pattern id="tp-rdiag" width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(-45)">
          <rect width="4" height="4" style={BG} />
          <line x1="0" y1="0" x2="0" y2="4" stroke="currentColor" strokeWidth="1.4" />
        </pattern>
        <pattern id="tp-cross" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <rect width="7" height="7" style={BG} />
          <line x1="0" y1="0" x2="0" y2="7" stroke="currentColor" strokeWidth="1.5" />
          <line x1="0" y1="0" x2="7" y2="0" stroke="currentColor" strokeWidth="1.5" />
        </pattern>
        <pattern id="tp-dots" width="5" height="5" patternUnits="userSpaceOnUse">
          <rect width="5" height="5" style={BG} />
          <rect x="1" y="1" width="2" height="2" fill="currentColor" />
        </pattern>
        <pattern id="tp-horiz" width="5" height="5" patternUnits="userSpaceOnUse">
          <rect width="5" height="5" style={BG} />
          <rect x="0" y="0" width="5" height="2" fill="currentColor" />
        </pattern>
        <pattern id="tp-vert" width="5" height="5" patternUnits="userSpaceOnUse">
          <rect width="5" height="5" style={BG} />
          <rect x="0" y="0" width="2" height="5" fill="currentColor" />
        </pattern>
        <pattern id="tp-check" width="8" height="8" patternUnits="userSpaceOnUse">
          <rect width="8" height="8" style={BG} />
          <rect x="0" y="0" width="4" height="4" fill="currentColor" />
          <rect x="4" y="4" width="4" height="4" fill="currentColor" />
        </pattern>
        <pattern id="tp-grid" width="6" height="6" patternUnits="userSpaceOnUse">
          <rect width="6" height="6" style={BG} />
          <path d="M6 0H0V6" fill="none" stroke="currentColor" strokeWidth="1" />
        </pattern>
      </defs>
    </svg>
  );
}

export function Swatch({ index, size = 12, color }: { index: number; size?: number; color?: string }) {
  return (
    <span
      aria-hidden="true"
      className="inline-block shrink-0"
      style={{ width: size, height: size, background: seriesFill(index, color) }}
    />
  );
}
