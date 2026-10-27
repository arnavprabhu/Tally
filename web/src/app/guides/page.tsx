import type { Metadata } from "next";
import Link from "next/link";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps } from "@/components/install-steps";
import { JsonLd, breadcrumbs } from "@/components/json-ld";
import { GUIDES } from "@/lib/guides";
import { OG_BASE, absUrl } from "@/lib/seo";

const DESCRIPTION =
  "Guides to tracking AI coding tool usage, cost and plan limits: Claude Code tokens and 5-hour limits, Codex rate limits, Cursor quota and real AI spend.";

export const metadata: Metadata = {
  title: "Guides: track AI coding usage, cost & limits",
  description: DESCRIPTION,
  keywords: ["Claude Code usage", "Claude Code limits", "Codex usage limits", "Cursor usage", "AI spend tracking", "AI subscription value"],
  alternates: { canonical: "/guides" },
  openGraph: { ...OG_BASE, title: "Guides: track AI coding usage, cost & limits — Tally", description: DESCRIPTION, url: "/guides" },
};

export default function GuidesIndex() {
  const url = absUrl("/guides");
  return (
    <>
      <JsonLd
        data={[
          {
            "@type": "CollectionPage",
            name: "Tally guides",
            description: DESCRIPTION,
            url,
            mainEntity: {
              "@type": "ItemList",
              numberOfItems: GUIDES.length,
              itemListElement: GUIDES.map((g, i) => ({
                "@type": "ListItem",
                position: i + 1,
                name: g.title,
                url: absUrl(`/guides/${g.slug}`),
              })),
            },
          },
          breadcrumbs([
            ["Home", absUrl("/")],
            ["Guides", url],
          ]),
        ]}
      />
      <SiteHeader />
      <main id="main" className="mx-auto max-w-[1240px] w-full px-4 sm:px-6 py-10 sm:py-14 grid grid-cols-1 gap-12">
        <header className="max-w-3xl">
          <nav aria-label="Breadcrumb" className="eyebrow mb-4">
            <Link href="/" className="link">Home</Link> <span aria-hidden="true">/</span> Guides
          </nav>
          <h1 className="h-display text-6xl sm:text-8xl mb-4">Guides</h1>
          <p className="text-lg">
            How to track usage, cost and plan limits for the AI coding tools you already use: Claude Code, Codex, Cursor
            and 100+ more. Each guide answers one question with real commands.
          </p>
        </header>

        <ol className="grid grid-cols-1 md:grid-cols-2 gap-[2px] bg-fg border-2 border-fg shadow-hard">
          {GUIDES.map((g, i) => (
            <li key={g.slug} className="bg-bg">
              <Link href={`/guides/${g.slug}`} className="group flex flex-col h-full p-5 sm:p-6 hover:bg-fg hover:text-bg">
                <span className="font-mono text-xs font-bold mb-5">{String(i + 1).padStart(2, "0")}</span>
                <h2 className="h-section text-2xl mb-3">{g.title}</h2>
                <p className="text-[15px] leading-snug opacity-80 mb-5">{g.description}</p>
                <span className="mt-auto font-mono text-xs font-bold uppercase tracking-wider">
                  Read guide →
                </span>
              </Link>
            </li>
          ))}
        </ol>

        <section aria-labelledby="start" className="grid grid-cols-1 lg:grid-cols-[1fr_1.2fr] gap-8 items-center">
          <div>
            <h2 id="start" className="h-section text-3xl sm:text-4xl mb-3">Start tracking</h2>
            <p className="text-[15px] max-w-md">
              Two commands per machine. Only hourly totals leave it — prompts, code and keys never do. Full reference in
              the <Link href="/docs" className="link">docs</Link>.
            </p>
          </div>
          <InstallSteps />
        </section>
      </main>
      <SiteFooter />
    </>
  );
}
