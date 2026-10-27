import { ImageResponse } from "next/og";

// Shared 1200×630 social card in the site's brutalist style (black rules, orange
// accent, tally mark). Used by every opengraph-image / twitter-image route.
export const OG_SIZE = { width: 1200, height: 630 };

const ACCENT = "#ff5a1f";

function Mark({ size }: { size: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 28 28">
      <rect x="1" y="1" width="26" height="26" fill={ACCENT} stroke="#000" strokeWidth="2" />
      <g stroke="#000" strokeWidth="2.5" strokeLinecap="square">
        <line x1="7" y1="6" x2="7" y2="22" />
        <line x1="11.5" y1="6" x2="11.5" y2="22" />
        <line x1="16" y1="6" x2="16" y2="22" />
        <line x1="20.5" y1="6" x2="20.5" y2="22" />
        <line x1="4" y1="19" x2="24" y2="9" />
      </g>
    </svg>
  );
}

export function ogImage({
  eyebrow,
  title,
  subtitle,
  footer = "tally.example.com",
}: {
  eyebrow: string;
  title: string;
  subtitle: string;
  footer?: string;
}) {
  const titleSize = title.length > 48 ? 64 : title.length > 30 ? 78 : 92;
  return new ImageResponse(
    (
      <div
        style={{
          width: "100%",
          height: "100%",
          display: "flex",
          flexDirection: "column",
          background: "#fff",
          color: "#000",
          border: "16px solid #000",
          padding: "48px 56px",
          fontFamily: "sans-serif",
        }}
      >
        <div style={{ display: "flex", alignItems: "center", gap: 18 }}>
          <Mark size={56} />
          <div style={{ fontSize: 44, fontWeight: 800, letterSpacing: -2 }}>Tally</div>
          <div
            style={{
              marginLeft: "auto",
              display: "flex",
              fontSize: 22,
              fontWeight: 700,
              textTransform: "uppercase",
              letterSpacing: 3,
              border: "3px solid #000",
              padding: "8px 14px",
            }}
          >
            {eyebrow}
          </div>
        </div>
        <div
          style={{
            display: "flex",
            marginTop: "auto",
            fontSize: titleSize,
            fontWeight: 800,
            lineHeight: 1.02,
            letterSpacing: -3,
          }}
        >
          {title}
        </div>
        <div style={{ display: "flex", marginTop: 24, fontSize: 30, lineHeight: 1.3, maxWidth: 1000 }}>{subtitle}</div>
        <div
          style={{
            display: "flex",
            marginTop: 36,
            borderTop: "4px solid #000",
            paddingTop: 18,
            alignItems: "center",
            fontSize: 22,
            fontWeight: 700,
            textTransform: "uppercase",
            letterSpacing: 2,
          }}
        >
          <span style={{ background: ACCENT, padding: "4px 12px" }}>Free</span>
          <span style={{ marginLeft: 16 }}>macOS · Linux · private by design</span>
          <span style={{ marginLeft: "auto" }}>{footer}</span>
        </div>
      </div>
    ),
    OG_SIZE,
  );
}
