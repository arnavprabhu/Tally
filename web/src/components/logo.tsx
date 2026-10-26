import Link from "next/link";

/** Five-bar tally mark — straight lines only. */
export function TallyMark({ size = 26, className = "" }: { size?: number; className?: string }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 28 28"
      aria-hidden="true"
      className={className}
      style={{ color: "currentColor" }}
    >
      <rect x="0" y="0" width="28" height="28" fill="currentColor" />
      <g stroke="var(--bg)" strokeWidth="2.5" strokeLinecap="square">
        <line x1="7" y1="6" x2="7" y2="22" />
        <line x1="11.5" y1="6" x2="11.5" y2="22" />
        <line x1="16" y1="6" x2="16" y2="22" />
        <line x1="20.5" y1="6" x2="20.5" y2="22" />
        <line x1="4" y1="19" x2="24" y2="9" />
      </g>
    </svg>
  );
}

export function Logo({ href = "/" }: { href?: string }) {
  return (
    <Link href={href} className="inline-flex items-center gap-2.5 group" aria-label="Tally home">
      <TallyMark />
      <span className="h-section text-[22px] tracking-[-0.04em] leading-none">Tally</span>
    </Link>
  );
}
