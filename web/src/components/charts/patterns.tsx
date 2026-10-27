/**
 * Series fills for B/W charts. Series are told apart by texture; only the lead series
 * gets the signal accent (still outlined, so it reads in grayscale too).
 * <PatternDefs/> is rendered once in the root layout (an invisible, zero-size SVG);
 * every chart references the patterns by id. Patterns use currentColor + var(--bg)
 * so they flip with the theme.
 */

const BG = { fill: "var(--bg)" } as const;

export const SERIES_FILLS = [
  "var(--accent)", // solid accent (lead series)
  "url(#tp-diag)", // diagonal hatch
  "var(--bg)", // outline only
  "url(#tp-cross)", // cross hatch
  "url(#tp-dots)", // dots
  "url(#tp-horiz)", // horizontal lines
  "url(#tp-vert)", // vertical lines
  "url(#tp-rdiag)", // reverse dense diagonal
  "url(#tp-check)", // checker
  "url(#tp-grid)", // open grid
] as const;

export function seriesFill(i: number): string {
  return SERIES_FILLS[i % SERIES_FILLS.length];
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

export function Swatch({ index, size = 14 }: { index: number; size?: number }) {
  return (
    <svg className="chart inline-block shrink-0" width={size} height={size} aria-hidden="true">
      <rect
        x="1"
        y="1"
        width={size - 2}
        height={size - 2}
        style={{ fill: seriesFill(index) }}
        stroke="currentColor"
        strokeWidth="2"
      />
    </svg>
  );
}
