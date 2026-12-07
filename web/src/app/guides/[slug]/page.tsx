import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { Fragment, type ReactNode } from "react";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps } from "@/components/install-steps";
import { JsonLd, breadcrumbs, faqPage } from "@/components/json-ld";
import { GUIDES, getGuide } from "@/lib/guides";
import { OG_BASE, SITE, absUrl } from "@/lib/seo";

type Props = { params: Promise<{ slug: string }> };

// Display names for the provider ids guides link to (/providers/<id>).
const PROVIDER_NAMES: Record<string, string> = {
  claude: "Claude Code",
  claudeplatform: "Claude Platform (Anthropic API)",
  codex: "Codex",
  openai: "OpenAI API",
  cursor: "Cursor",
  gemini: "Gemini CLI",
  copilot: "GitHub Copilot",
  openrouter: "OpenRouter",
};

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

/** "2026-10-27" → "October 27, 2026" without Date (no timezone drift). */
function fmtDate(ymd: string): string {
  const [y, m, d] = ymd.split("-").map(Number);
  return `${MONTHS[m - 1]} ${d}, ${y}`;
}

const LINK_RE = /\[([^\]]+)\]\((\/[^)\s]*)\)/g;

/** Renders plain text with inline `[text](/internal/path)` links. */
function Inline({ text }: { text: string }) {
  const out: ReactNode[] = [];
  let last = 0;
  for (const m of text.matchAll(LINK_RE)) {
    const i = m.index ?? 0;
    if (i > last) out.push(text.slice(last, i));
    out.push(
      <Link key={i} href={m[2]} className="link">
        {m[1]}
      </Link>,
    );
    last = i + m[0].length;
  }
  if (last < text.length) out.push(text.slice(last));
  return out.map((n, i) => <Fragment key={i}>{n}</Fragment>);
}

export function generateStaticParams() {
  return GUIDES.map((g) => ({ slug: g.slug }));
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { slug } = await params;
  const g = getGuide(slug);
  if (!g) return {};
  const path = `/guides/${g.slug}`;
  return {
    title: g.title,
    description: g.description,
    keywords: g.keywords,
    alternates: { canonical: path },
    openGraph: {
      ...OG_BASE,
      type: "article",
      title: `${g.title} — Tally`,
      description: g.description,
      url: path,
      publishedTime: g.updated,
      modifiedTime: g.updated,
    },
  };
}

function H2({ id, n, children }: { id: string; n: string; children: ReactNode }) {
  return (
    <h2 id={id} className="scroll-mt-24 flex items-baseline gap-4 mb-5 pb-3 border-b-2 border-fg">
      <span className="font-mono text-sm font-bold">{n}</span>
      <span className="h-section text-2xl sm:text-3xl">{children}</span>
    </h2>
  );
}

export default async function GuidePage({ params }: Props) {
  const { slug } = await params;
  const g = getGuide(slug);
  if (!g) notFound();

  const url = absUrl(`/guides/${g.slug}`);
  const others = GUIDES.filter((o) => o.slug !== g.slug);
  const toc: [string, string][] = [
    ...g.sections.map((s): [string, string] => [s.id, s.heading]),
    ["faq", "FAQ"],
    ["start", "Get started"],
  ];

  return (
    <>
      <JsonLd
        data={[
          {
            "@type": "TechArticle",
            headline: g.title,
            description: g.description,
            datePublished: g.updated,
            dateModified: g.updated,
            author: { "@type": "Person", name: SITE.author },
            publisher: { "@type": "Organization", name: "Tally", url: absUrl("/") },
            mainEntityOfPage: url,
            keywords: g.keywords.join(", "),
          },
          breadcrumbs([
            ["Home", absUrl("/")],
            ["Guides", absUrl("/guides")],
            [g.title, url],
          ]),
          faqPage(g.faq),
        ]}
      />
      <SiteHeader />
      <div className="mx-auto max-w-[1240px] w-full px-4 sm:px-6 grid grid-cols-1 lg:grid-cols-[220px_minmax(0,1fr)] gap-10 py-10 sm:py-14">
        <aside className="lg:sticky lg:top-24 self-start hidden lg:block">
          <p className="eyebrow mb-3">On this page</p>
          <nav aria-label="On this page" className="panel-flat">
            <ol>
              {toc.map(([id, label], i) => (
                <li key={id} className="border-b-2 border-fg last:border-b-0">
                  <a
                    href={`#${id}`}
                    className="flex gap-3 px-3 py-2.5 items-baseline font-mono text-xs font-bold uppercase tracking-wider hover:bg-fg hover:text-bg"
                  >
                    <span className="text-muted">{String(i + 1).padStart(2, "0")}</span>
                    <span>{label}</span>
                  </a>
                </li>
              ))}
            </ol>
          </nav>
        </aside>

        <main id="main" className="min-w-0 grid grid-cols-1 gap-14 max-w-[820px]">
          <header>
            <nav aria-label="Breadcrumb" className="eyebrow mb-4">
              <Link href="/" className="link">Home</Link> <span aria-hidden="true">/</span>{" "}
              <Link href="/guides" className="link">Guides</Link>
            </nav>
            <h1 className="h-display text-4xl sm:text-6xl mb-4">{g.title}</h1>
            <p className="eyebrow mb-6">
              Updated <time dateTime={g.updated}>{fmtDate(g.updated)}</time> · {SITE.author}
            </p>
            <p className="panel p-5 text-lg leading-snug">{g.summary}</p>
          </header>

          {g.sections.map((s, i) => (
            <section key={s.id} aria-labelledby={s.id}>
              <H2 id={s.id} n={String(i + 1).padStart(2, "0")}>
                {s.heading}
              </H2>
              <div className="grid grid-cols-1 gap-4 text-[16px] leading-relaxed">
                {s.paragraphs.map((p, j) => (
                  <p key={j}>
                    <Inline text={p} />
                  </p>
                ))}
                {s.bullets && (
                  <ul className="panel-flat divide-y-2 divide-fg">
                    {s.bullets.map((b, j) => (
                      <li key={j} className="flex gap-3 px-4 py-2.5 text-[15px]">
                        <span aria-hidden="true" className="font-mono font-bold">+</span>
                        <span>
                          <Inline text={b} />
                        </span>
                      </li>
                    ))}
                  </ul>
                )}
                {s.code && (
                  <pre className="panel-flat inv p-4 overflow-x-auto font-mono text-[13px] leading-relaxed">
                    <code>{s.code}</code>
                  </pre>
                )}
              </div>
            </section>
          ))}

          <section aria-labelledby="faq">
            <H2 id="faq" n="FAQ">
              Frequently asked questions
            </H2>
            <div className="panel-flat divide-y-2 divide-fg">
              {g.faq.map(([q, a]) => (
                <details key={q} className="group">
                  <summary className="cursor-pointer list-none flex justify-between gap-4 px-4 py-3 font-bold hover:bg-fg hover:text-bg">
                    <h3 className="text-[16px]">{q}</h3>
                    <span aria-hidden="true" className="font-mono group-open:rotate-45 transition-transform">+</span>
                  </summary>
                  <p className="px-4 pb-4 pt-1 text-[15px] leading-relaxed">{a}</p>
                </details>
              ))}
            </div>
          </section>

          <section aria-labelledby="start">
            <H2 id="start" n="GO">
              Get started
            </H2>
            <p className="text-[15px] mb-4">
              Install the agent on each machine and link it to your account. It is free, runs on macOS and Linux, and
              uploads only hourly totals. See the <Link href="/docs" className="link">docs</Link> for every command and the{" "}
              <Link href="/privacy" className="link">privacy policy</Link> for exactly what is collected.
            </p>
            <InstallSteps />
            <div className="mt-5 flex flex-wrap gap-3">
              <Link href="/dashboard" className="btn btn-primary">
                Open dashboard
              </Link>
              <Link href="/docs" className="btn">
                Read the docs
              </Link>
            </div>
          </section>

          <section aria-labelledby="related">
            <h2 id="related" className="label mb-4">
              Related
            </h2>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-[2px] bg-fg border-2 border-fg">
              <div className="bg-bg p-5">
                <p className="eyebrow mb-3">Providers</p>
                <ul className="grid gap-2 text-[15px]">
                  {g.related.map((id) => (
                    <li key={id}>
                      <Link href={`/providers/${id}`} className="link">
                        {PROVIDER_NAMES[id] ?? id}
                      </Link>{" "}
                      <span className="font-mono text-xs text-muted">{id}</span>
                    </li>
                  ))}
                </ul>
              </div>
              <div className="bg-bg p-5">
                <p className="eyebrow mb-3">Guides</p>
                <ul className="grid gap-2 text-[15px]">
                  {others.map((o) => (
                    <li key={o.slug}>
                      <Link href={`/guides/${o.slug}`} className="link">
                        {o.title}
                      </Link>
                    </li>
                  ))}
                </ul>
              </div>
            </div>
          </section>
        </main>
      </div>
      <SiteFooter />
    </>
  );
}
