import type { Metadata } from "next";
import Link from "next/link";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps } from "@/components/install-steps";
import { JsonLd, breadcrumbs, faqPage } from "@/components/json-ld";
import { RichText, plainText } from "@/components/rich-text";
import { CHECKED, COMPARISONS, HUB, HUB_COLUMNS, TALLY } from "@/lib/compare";
import { absUrl, pageSeo } from "@/lib/seo";

export const metadata: Metadata = {
  title: HUB.metaTitle,
  description: HUB.description,
  ...pageSeo("/compare", HUB.metaTitle, HUB.description),
};

function fmtDate(ymd: string) {
  return new Date(`${ymd}T12:00:00Z`).toLocaleDateString("en-US", { year: "numeric", month: "long", day: "numeric", timeZone: "UTC" });
}

export default function CompareHub() {
  const rows: { name: string; href: string | null; category: string; cells: string[] }[] = [
    { name: "Tally", href: null, category: "Hosted tracker + agent", cells: HUB_COLUMNS.map((c) => TALLY[c]) },
    ...COMPARISONS.map((c) => ({
      name: c.name,
      href: `/compare/${c.slug}`,
      category: c.category,
      cells: HUB_COLUMNS.map((col) => c.facts.find((f) => f.label === col)?.them ?? "—"),
    })),
  ];

  return (
    <>
      <JsonLd
        data={[
          {
            "@type": "CollectionPage",
            name: HUB.title,
            description: HUB.description,
            url: absUrl("/compare"),
            dateModified: CHECKED,
            mainEntity: {
              "@type": "ItemList",
              numberOfItems: COMPARISONS.length,
              itemListElement: COMPARISONS.map((c, i) => ({
                "@type": "ListItem",
                position: i + 1,
                name: c.title,
                url: absUrl(`/compare/${c.slug}`),
              })),
            },
          },
          breadcrumbs([
            ["Home", absUrl("/")],
            ["Compare", absUrl("/compare")],
          ]),
          faqPage(HUB.faq.map(([q, a]) => [q, plainText(a)])),
        ]}
      />
      <SiteHeader />
      <main id="main" className="flex-1 mx-auto max-w-[1240px] w-full px-4 sm:px-6 py-10 sm:py-14 grid grid-cols-1 gap-14">
        <header className="max-w-4xl">
          <nav aria-label="Breadcrumb" className="eyebrow mb-4">
            <Link href="/" className="link">Home</Link> / Compare
          </nav>
          <h1 className="h-display text-4xl sm:text-6xl mb-6">{HUB.title}</h1>
          <p className="text-lg leading-snug">
            <RichText text={HUB.intro} />
          </p>
          <p className="eyebrow mt-5">Last checked {fmtDate(CHECKED)} · facts from each project&apos;s own README or docs</p>
        </header>

        <section aria-labelledby="table">
          <h2 id="table" className="h-section text-3xl sm:text-4xl mb-5 pb-3 border-b-2 border-fg">At a glance</h2>
          <div className="panel overflow-x-auto">
            <table className="tbl min-w-[1100px] align-top">
              <thead>
                <tr>
                  <th scope="col">Tool</th>
                  {HUB_COLUMNS.map((c) => (
                    <th key={c} scope="col">{c}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.name} className={r.href ? "" : "hl"}>
                    <td className="align-top whitespace-nowrap">
                      {r.href ? (
                        <Link href={r.href} className="link font-bold">{r.name}</Link>
                      ) : (
                        <span className="font-bold">{r.name}</span>
                      )}
                      <div className="text-[11px] opacity-70 mt-1">{r.category}</div>
                    </td>
                    {r.cells.map((cell, i) => (
                      <td key={i} className="font-sans text-[13px] leading-snug align-top">{cell}</td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>

        <section aria-labelledby="pick">
          <h2 id="pick" className="h-section text-3xl sm:text-4xl mb-5 pb-3 border-b-2 border-fg">Which should you pick?</h2>
          <ul className="grid gap-3 text-[15px] max-w-4xl">
            {HUB.pick.map((p) => (
              <li key={p} className="flex gap-3">
                <span aria-hidden="true" className="font-mono font-bold">→</span>
                <span><RichText text={p} /></span>
              </li>
            ))}
          </ul>
        </section>

        <section aria-labelledby="pages">
          <h2 id="pages" className="h-section text-3xl mb-5 pb-3 border-b-2 border-fg">Side-by-side comparisons</h2>
          <ul className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-[2px] bg-fg border-2 border-fg">
            {COMPARISONS.map((c) => (
              <li key={c.slug} className="bg-bg">
                <Link href={`/compare/${c.slug}`} className="block p-5 h-full hover:bg-grid group">
                  <span className="eyebrow block mb-2">{c.category}</span>
                  <span className="h-section text-lg block group-hover:underline">{c.title}</span>
                  <span className="block text-[14px] text-muted mt-2 leading-snug">{c.oneLiner}</span>
                </Link>
              </li>
            ))}
          </ul>
        </section>

        <section aria-labelledby="faq">
          <h2 id="faq" className="h-section text-3xl sm:text-4xl mb-5 pb-3 border-b-2 border-fg">FAQ</h2>
          <div className="grid gap-[2px] bg-fg border-2 border-fg">
            {HUB.faq.map(([q, a]) => (
              <details key={q} className="bg-bg group" open>
                <summary className="cursor-pointer p-4 font-bold text-[17px] list-none flex justify-between gap-4">
                  <h3>{q}</h3>
                  <span aria-hidden="true" className="font-mono group-open:rotate-45 transition-transform">+</span>
                </summary>
                <p className="px-4 pb-4 text-[15px] leading-relaxed max-w-[900px]">
                  <RichText text={a} />
                </p>
              </details>
            ))}
          </div>
        </section>

        <section className="grid grid-cols-1 lg:grid-cols-2 gap-8 items-center">
          <h2 className="h-display text-4xl sm:text-5xl">Try Tally free.</h2>
          <InstallSteps />
        </section>
      </main>
      <SiteFooter />
    </>
  );
}
