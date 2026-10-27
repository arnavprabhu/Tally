import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps } from "@/components/install-steps";
import { JsonLd, breadcrumbs, faqPage } from "@/components/json-ld";
import { RichText, plainText } from "@/components/rich-text";
import { CATEGORY_NOTES, COMPARISONS, getComparison } from "@/lib/compare";
import { absUrl, pageSeo } from "@/lib/seo";

type Props = { params: Promise<{ slug: string }> };

export function generateStaticParams() {
  return COMPARISONS.map((c) => ({ slug: c.slug }));
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { slug } = await params;
  const c = getComparison(slug);
  if (!c) return {};
  return {
    title: c.title,
    description: c.description,
    keywords: [`${c.name} alternative`, `Tally vs ${c.name}`, `${c.name} vs Tally`, "Claude Code usage tracker", "AI usage tracker"],
    ...pageSeo(`/compare/${c.slug}`, c.title, c.description),
  };
}

function fmtDate(ymd: string) {
  return new Date(`${ymd}T12:00:00Z`).toLocaleDateString("en-US", { year: "numeric", month: "long", day: "numeric", timeZone: "UTC" });
}

export default async function ComparePage({ params }: Props) {
  const { slug } = await params;
  const c = getComparison(slug);
  if (!c) notFound();
  const url = absUrl(`/compare/${c.slug}`);
  const others = COMPARISONS.filter((x) => x.slug !== c.slug);
  const note = CATEGORY_NOTES[c.category];

  return (
    <>
      <JsonLd
        data={[
          {
            "@type": "Article",
            headline: c.title,
            description: c.description,
            url,
            dateModified: c.checked,
            about: [
              { "@type": "SoftwareApplication", name: "Tally", url: absUrl("/") },
              { "@type": "SoftwareApplication", name: c.name, url: c.url },
            ],
            citation: c.sources,
          },
          breadcrumbs([
            ["Home", absUrl("/")],
            ["Compare", absUrl("/compare")],
            [c.title, url],
          ]),
          faqPage(c.faq.map(([q, a]) => [q, plainText(a)])),
        ]}
      />
      <SiteHeader />
      <main id="main" className="flex-1 mx-auto max-w-[1240px] w-full px-4 sm:px-6 py-10 sm:py-14 grid grid-cols-1 gap-14">
        <header className="max-w-4xl">
          <nav aria-label="Breadcrumb" className="eyebrow mb-4">
            <Link href="/" className="link">Home</Link> / <Link href="/compare" className="link">Compare</Link> / {c.name}
          </nav>
          <p className="eyebrow mb-3">{c.category}</p>
          <h1 className="h-display text-4xl sm:text-6xl mb-6">{c.title}</h1>
          <p className="text-lg leading-snug">
            <RichText text={c.summary} />
          </p>
          <p className="eyebrow mt-5">Last checked {fmtDate(c.checked)}</p>
        </header>

        <section aria-labelledby="table">
          <h2 id="table" className="h-section text-3xl sm:text-4xl mb-5 pb-3 border-b-2 border-fg">
            Tally vs {c.name}, side by side
          </h2>
          <div className="panel overflow-x-auto">
            <table className="tbl table-fixed min-w-[720px]">
              <colgroup>
                <col className="w-[20%]" />
                <col className="w-[40%]" />
                <col className="w-[40%]" />
              </colgroup>
              <thead>
                <tr>
                  <th scope="col"> </th>
                  <th scope="col">Tally</th>
                  <th scope="col">{c.name}</th>
                </tr>
              </thead>
              <tbody>
                {c.facts.map((f) => (
                  <tr key={f.label}>
                    <td className="label align-top">{f.label}</td>
                    <td className="font-sans text-[14px] leading-snug align-top">{f.tally || "—"}</td>
                    <td className="font-sans text-[14px] leading-snug align-top">{f.them || "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {note && <p className="text-[15px] mt-4 max-w-4xl text-muted">{note}</p>}
        </section>

        <section aria-labelledby="choose" className="grid grid-cols-1 md:grid-cols-2 gap-[2px] bg-fg border-2 border-fg">
          <h2 id="choose" className="sr-only">Which to choose</h2>
          <div className="bg-bg p-5 sm:p-6">
            <h3 className="h-section text-2xl mb-4">Choose {c.name} if</h3>
            <ul className="grid gap-2 text-[15px]">
              {c.chooseThemIf.map((x) => (
                <li key={x} className="flex gap-2"><span aria-hidden="true">+</span><span><RichText text={x} /></span></li>
              ))}
            </ul>
          </div>
          <div className="bg-bg p-5 sm:p-6">
            <h3 className="h-section text-2xl mb-4">Choose Tally if</h3>
            <ul className="grid gap-2 text-[15px]">
              {c.chooseTallyIf.map((x) => (
                <li key={x} className="flex gap-2"><span aria-hidden="true">+</span><span><RichText text={x} /></span></li>
              ))}
            </ul>
          </div>
        </section>

        <section aria-labelledby="faq">
          <h2 id="faq" className="h-section text-3xl sm:text-4xl mb-5 pb-3 border-b-2 border-fg">FAQ</h2>
          <div className="grid gap-[2px] bg-fg border-2 border-fg">
            {c.faq.map(([q, a]) => (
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

        <section className="grid grid-cols-1 lg:grid-cols-2 gap-10">
          <div>
            <h2 className="h-section text-2xl mb-4 pb-3 border-b-2 border-fg">Sources</h2>
            <ul className="grid gap-2 text-[14px] break-all">
              {c.sources.map((s) => (
                <li key={s}>
                  <a href={s} className="link" rel="noopener nofollow" target="_blank">{s}</a>
                </li>
              ))}
            </ul>
            <p className="text-[13px] text-muted mt-3">
              Facts about {c.name} come from these pages as of {fmtDate(c.checked)}. Spotted something out of date? Email
              the maker and it will be fixed.
            </p>
            <h2 className="h-section text-2xl mt-8 mb-4 pb-3 border-b-2 border-fg">More comparisons</h2>
            <ul className="grid grid-cols-1 sm:grid-cols-2 gap-x-6 gap-y-2">
              {others.map((o) => (
                <li key={o.slug}><Link href={`/compare/${o.slug}`} className="link">Tally vs {o.name}</Link></li>
              ))}
              <li><Link href="/compare" className="link font-bold">All tools compared →</Link></li>
            </ul>
          </div>
          <div className="grid gap-3 content-start">
            <p className="label">Try Tally free</p>
            <InstallSteps />
          </div>
        </section>
      </main>
      <SiteFooter />
    </>
  );
}
