import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps } from "@/components/install-steps";
import { JsonLd, breadcrumbs, faqPage } from "@/components/json-ld";
import { RichText, plainText } from "@/components/rich-text";
import { TrackTags } from "@/components/track-tags";
import { getProviderDoc, getProviderDocs } from "@/lib/data/provider-docs";
import { FEATURED_PROVIDERS, NEVER_UPLOADED, UPLOADED } from "@/lib/content";
import { providerDescription, providerFaq, providerIntro, providerTitle, trackedThings } from "@/lib/provider-copy";
import { OG_BASE, SITE, absUrl, installCommandFor } from "@/lib/seo";

export async function generateStaticParams() {
  const { providers } = await getProviderDocs();
  return providers.map((p) => ({ id: p.id }));
}

export async function generateMetadata({ params }: PageProps<"/providers/[id]">): Promise<Metadata> {
  const { id } = await params;
  const p = await getProviderDoc(id);
  if (!p) return {};
  const title = providerTitle(p);
  const description = providerDescription(p);
  return {
    title,
    description,
    keywords: [`${p.name} usage`, `${p.name} cost`, `${p.name} limits`, `${p.name} tracker`, `${p.name} token usage`, "AI usage tracker"],
    alternates: { canonical: `/providers/${p.id}` },
    openGraph: { ...OG_BASE, title: `${title} — Tally`, description, url: `/providers/${p.id}` },
    twitter: { card: "summary_large_image", title: `${title} — Tally`, description },
  };
}

const STATUS_NOTE: Record<string, string> = {
  implemented: "Supported",
  partial: "Partial support",
  "manual-credential": "Needs a pasted credential",
};

export default async function ProviderPage({ params }: PageProps<"/providers/[id]">) {
  const { id } = await params;
  const p = await getProviderDoc(id);
  if (!p) notFound();
  const { providers } = await getProviderDocs();
  const install = installCommandFor();
  const title = providerTitle(p);
  const intro = providerIntro(p);
  const faq = providerFaq(p, install);
  const things = trackedThings(p);
  const sameGroup = providers.filter((x) => x.group === p.group && x.id !== p.id).slice(0, 9);
  const featured = FEATURED_PROVIDERS.filter((x) => x !== p.id && !sameGroup.some((s) => s.id === x))
    .map((x) => providers.find((y) => y.id === x))
    .filter((x): x is NonNullable<typeof x> => Boolean(x))
    .slice(0, 6);
  const url = absUrl(`/providers/${p.id}`);

  return (
    <>
      <JsonLd
        data={[
          {
            "@type": "WebPage",
            name: title,
            description: providerDescription(p),
            url,
            about: { "@type": "Thing", name: p.name },
            mainEntity: {
              "@type": "SoftwareApplication",
              name: "Tally",
              applicationCategory: "DeveloperApplication",
              operatingSystem: SITE.platforms,
              url: absUrl("/"),
              offers: { "@type": "Offer", price: "0", priceCurrency: "USD" },
              featureList: things.map((t) => `${p.name} ${t}`),
            },
          },
          {
            "@type": "HowTo",
            name: `How to track ${p.name} usage with Tally`,
            totalTime: "PT2M",
            step: [
              { "@type": "HowToStep", name: "Install the agent", text: `Run: ${install}` },
              { "@type": "HowToStep", name: "Link the machine", text: "Run tally login and approve the code in your browser." },
              ...(p.setup ? [{ "@type": "HowToStep", name: `Set up ${p.name}`, text: plainText(p.setup) }] : []),
              { "@type": "HowToStep", name: "Open the dashboard", text: `${p.name} usage appears on the dashboard within minutes.` },
            ],
          },
          breadcrumbs([
            ["Home", absUrl("/")],
            ["Providers", absUrl("/providers")],
            [p.name, url],
          ]),
          faqPage(faq.map(([q, a]) => [q, plainText(a)])),
        ]}
      />
      <SiteHeader />
      <main id="main" className="flex-1 mx-auto max-w-[1240px] w-full px-4 sm:px-6 py-10 sm:py-14 grid grid-cols-1 gap-14">
        <header className="grid grid-cols-1 lg:grid-cols-[1.2fr_1fr] gap-10 items-start">
          <div>
            <nav aria-label="Breadcrumb" className="eyebrow mb-4">
              <Link href="/" className="link">Home</Link> / <Link href="/providers" className="link">Providers</Link> / {p.name}
            </nav>
            <p className="eyebrow mb-3">
              {p.group} · {p.kind}
            </p>
            <h1 className="h-display text-5xl sm:text-6xl mb-6">{title}</h1>
            <p className="text-lg leading-snug max-w-2xl">
              <RichText text={intro} />
            </p>
            <div className="mt-6 flex flex-wrap items-center gap-3">
              <TrackTags p={p} />
              {p.status && STATUS_NOTE[p.status] && (
                <span className={`tag ${p.status === "implemented" ? "tag-solid" : "tag-muted"}`}>{STATUS_NOTE[p.status]}</span>
              )}
            </div>
          </div>
          <div className="grid gap-3">
            <p className="label">Start tracking {p.name}</p>
            <InstallSteps />
            <Link href="/dashboard" className="btn btn-primary justify-self-start">
              Open dashboard
            </Link>
          </div>
        </header>

        <section aria-labelledby="what">
          <h2 id="what" className="h-section text-3xl sm:text-4xl mb-5 pb-3 border-b-2 border-fg">
            What Tally shows for {p.name}
          </h2>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-[2px] bg-fg border-2 border-fg">
            {(
              [
                ["Tokens", p.tracks.tokens, "Input, output, cache read/write and reasoning tokens per hour, model, project and machine."],
                ["Cost", p.tracks.tokens || p.tracks.spend, "API-equivalent value at list prices, plus real billed spend where the provider reports it."],
                ["Plan limits", p.tracks.limits, "Quota windows as percent used with reset countdowns, 30 days of history and threshold alerts."],
                ["Credits", p.tracks.credits, "Credit balances and prepaid amounts, so you see a top-up coming."],
              ] as const
            ).map(([label, on, desc]) => (
              <div key={label} className={`p-5 bg-bg ${on ? "" : "hatch-faint"}`}>
                <p className="label mb-2">
                  {on ? "✓" : "—"} {label}
                </p>
                <p className={`text-[15px] leading-snug ${on ? "" : "text-muted line-through"}`}>{desc}</p>
              </div>
            ))}
          </div>
        </section>

        <section aria-labelledby="setup" className="grid grid-cols-1 lg:grid-cols-2 gap-10">
          <div>
            <h2 id="setup" className="h-section text-3xl mb-5 pb-3 border-b-2 border-fg">
              Setup
            </h2>
            <ol className="grid gap-4 text-[15px]">
              <li>
                <span className="label mr-2">01</span> Install: <code className="kbd break-all">{install}</code>
              </li>
              <li>
                <span className="label mr-2">02</span> Link the machine: <code className="kbd">tally login</code>, then approve
                the code in your browser.
              </li>
              <li>
                <span className="label mr-2">03</span> {p.name}: {p.setup ? <RichText text={p.setup} /> : "detected automatically."}
              </li>
              <li>
                <span className="label mr-2">04</span> Check it: <code className="kbd">tally providers</code> lists{" "}
                <code className="kbd">{p.id}</code> as detected and enabled.
              </li>
            </ol>
          </div>
          <div>
            <h2 className="h-section text-3xl mb-5 pb-3 border-b-2 border-fg">Privacy</h2>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-[2px] bg-fg border-2 border-fg">
              <div className="bg-bg p-4">
                <p className="label mb-2">Uploaded</p>
                <ul className="font-mono text-[13px] grid gap-1">
                  {UPLOADED.map((x) => (
                    <li key={x}>+ {x}</li>
                  ))}
                </ul>
              </div>
              <div className="bg-bg p-4 hatch-faint">
                <p className="label mb-2">Never uploaded</p>
                <ul className="font-mono text-[13px] grid gap-1">
                  {NEVER_UPLOADED.map((x) => (
                    <li key={x} className="line-through decoration-2">{x}</li>
                  ))}
                </ul>
              </div>
            </div>
          </div>
        </section>

        {p.source && (
          <section aria-labelledby="source">
            <h2 id="source" className="h-section text-3xl mb-5 pb-3 border-b-2 border-fg">
              Where the data comes from
            </h2>
            <p className="text-[15px] leading-relaxed max-w-[900px] break-words">{p.source}</p>
            <p className="text-[13px] text-muted mt-3">
              Files and databases are opened read-only. Run <code className="kbd">tally sync --dry-run --provider {p.id}</code>{" "}
              to print exactly what would be uploaded.
            </p>
          </section>
        )}

        <section aria-labelledby="faq">
          <h2 id="faq" className="h-section text-3xl sm:text-4xl mb-5 pb-3 border-b-2 border-fg">
            {p.name} tracking FAQ
          </h2>
          <div className="grid gap-[2px] bg-fg border-2 border-fg">
            {faq.map(([q, a]) => (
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

        <section aria-labelledby="related" className="grid grid-cols-1 lg:grid-cols-2 gap-10">
          {sameGroup.length > 0 && (
            <div>
              <h2 id="related" className="h-section text-2xl mb-4 pb-3 border-b-2 border-fg">
                More {p.group.toLowerCase()}
              </h2>
              <ul className="grid grid-cols-1 sm:grid-cols-2 gap-x-6 gap-y-2">
                {sameGroup.map((x) => (
                  <li key={x.id}>
                    <Link href={`/providers/${x.id}`} className="link">
                      Track {x.name}
                    </Link>
                  </li>
                ))}
              </ul>
            </div>
          )}
          <div>
            <h2 className="h-section text-2xl mb-4 pb-3 border-b-2 border-fg">Popular</h2>
            <ul className="grid grid-cols-1 sm:grid-cols-2 gap-x-6 gap-y-2">
              {featured.map((x) => (
                <li key={x.id}>
                  <Link href={`/providers/${x.id}`} className="link">
                    Track {x.name}
                  </Link>
                </li>
              ))}
              <li>
                <Link href="/providers" className="link font-bold">
                  All {providers.length} providers →
                </Link>
              </li>
            </ul>
          </div>
        </section>
      </main>
      <SiteFooter />
    </>
  );
}
