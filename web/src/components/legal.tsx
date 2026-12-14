import Link from "next/link";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { LEGAL } from "@/lib/legal";

// Shared layout and typography for /privacy, /terms, /cookies and /open-source.

export const LEGAL_LINKS: [string, string][] = [
  ["/privacy", "Privacy Policy"],
  ["/terms", "Terms of Service"],
  ["/cookies", "Cookie Policy"],
  ["/open-source", "Open-source notices"],
];

export function LegalPage({
  title,
  intro,
  toc,
  current,
  children,
}: {
  title: string;
  intro: React.ReactNode;
  toc: [string, string][];
  current: string;
  children: React.ReactNode;
}) {
  return (
    <>
      <SiteHeader />
      <div className="mx-auto max-w-[1240px] w-full px-4 sm:px-6 grid grid-cols-1 lg:grid-cols-[240px_minmax(0,1fr)] gap-10 py-10 sm:py-14">
        <aside className="lg:sticky lg:top-24 self-start grid gap-6">
          <div>
            <p className="eyebrow mb-3">Legal</p>
            <nav aria-label="Legal documents" className="panel-flat">
              <ul>
                {LEGAL_LINKS.map(([href, label]) => (
                  <li key={href} className="border-b-2 border-fg last:border-b-0">
                    <Link
                      href={href}
                      aria-current={href === current ? "page" : undefined}
                      className={`flex px-3 h-10 items-center font-mono text-xs font-bold uppercase tracking-wider hover:bg-fg hover:text-bg ${href === current ? "inv" : ""}`}
                    >
                      {label}
                    </Link>
                  </li>
                ))}
              </ul>
            </nav>
          </div>
          {toc.length > 0 && (
            <div className="hidden lg:block">
              <p className="eyebrow mb-3">On this page</p>
              <ol className="grid gap-1.5 text-sm">
                {toc.map(([id, label], i) => (
                  <li key={id}>
                    <a href={`#${id}`} className="link">
                      {i + 1}. {label}
                    </a>
                  </li>
                ))}
              </ol>
            </div>
          )}
        </aside>

        <main id="main" className="min-w-0 max-w-[820px] grid grid-cols-1 gap-10">
          <header>
            <h1 className="h-display text-5xl sm:text-7xl mb-4">{title}</h1>
            <p className="eyebrow mb-5">Last updated {LEGAL.updated}</p>
            <div className="text-lg leading-snug grid gap-3">{intro}</div>
          </header>
          {children}
        </main>
      </div>
      <SiteFooter />
    </>
  );
}

export function Section({ id, n, title, children }: { id: string; n: number; title: string; children: React.ReactNode }) {
  return (
    <section aria-labelledby={`${id}-h`} className="grid gap-3 text-[15px] leading-relaxed">
      <h2 id={id} className="scroll-mt-24 flex items-baseline gap-4 pb-3 border-b-2 border-fg">
        <span className="font-mono text-sm font-bold">{String(n).padStart(2, "0")}</span>
        <span id={`${id}-h`} className="h-section text-2xl sm:text-3xl">
          {title}
        </span>
      </h2>
      {children}
    </section>
  );
}

export function H3({ children }: { children: React.ReactNode }) {
  return <h3 className="font-bold text-base mt-3">{children}</h3>;
}

export function List({ children }: { children: React.ReactNode }) {
  return <ul className="list-disc pl-6 grid gap-1.5">{children}</ul>;
}

export function Table({ head, rows }: { head: string[]; rows: React.ReactNode[][] }) {
  return (
    <div className="panel overflow-x-auto">
      <table className="w-full text-sm border-collapse min-w-[560px]">
        <thead>
          <tr className="inv">
            {head.map((h) => (
              <th key={h} className="text-left font-mono text-xs uppercase tracking-wider px-3 py-2 align-bottom">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={i} className="border-t-2 border-fg align-top">
              {r.map((c, j) => (
                <td key={j} className={`px-3 py-2 ${j === 0 ? "font-bold" : ""}`}>
                  {c}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** The operator's contact address, or neutral wording when this install publishes none. */
export function Mail() {
  if (!LEGAL.email) return <>the operator of this server</>;
  return (
    <a href={`mailto:${LEGAL.email}`} className="link">
      {LEGAL.email}
    </a>
  );
}

/** Operator name, location and email, each on its own line when set. */
export function ContactBlock() {
  return (
    <p>
      {LEGAL.operatorName || "The operator of this Tally server"}
      {LEGAL.location && (
        <>
          <br />
          {LEGAL.location}
        </>
      )}
      {LEGAL.email && (
        <>
          <br />
          Email: <Mail />
        </>
      )}
    </p>
  );
}

export function Caps({ children }: { children: React.ReactNode }) {
  return <p className="uppercase text-[14px] leading-relaxed font-medium">{children}</p>;
}
