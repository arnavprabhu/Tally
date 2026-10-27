import type { Metadata } from "next";
import Link from "next/link";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps } from "@/components/install-steps";
import { JsonLd, breadcrumbs } from "@/components/json-ld";
import { TrackTags } from "@/components/track-tags";
import { GROUP_ORDER, getProviderDocs } from "@/lib/data/provider-docs";
import { OG_BASE, absUrl } from "@/lib/seo";

export async function generateMetadata(): Promise<Metadata> {
  const { providers } = await getProviderDocs();
  return {
    title: `${providers.length} supported AI tools: usage, cost & limit tracking`,
    description:
      "Every AI tool Tally tracks: Claude Code, Codex, Cursor, Gemini CLI, Copilot, OpenRouter, OpenAI, Anthropic and 100+ more. Tokens, cost, spend and plan limits in one dashboard.",
    alternates: { canonical: "/providers" },
    openGraph: { ...OG_BASE, url: "/providers" },
  };
}

export default async function ProvidersPage() {
  const { providers } = await getProviderDocs();
  const groups = new Map<string, typeof providers>();
  for (const p of providers) groups.set(p.group, [...(groups.get(p.group) ?? []), p]);
  const ordered = [...groups.entries()].sort(
    ([a], [b]) => (GROUP_ORDER.indexOf(a) + 1 || 99) - (GROUP_ORDER.indexOf(b) + 1 || 99),
  );

  return (
    <>
      <JsonLd
        data={[
          {
            "@type": "CollectionPage",
            name: `AI tools supported by Tally (${providers.length})`,
            url: absUrl("/providers"),
            isPartOf: { "@type": "WebSite", name: "Tally", url: absUrl("/") },
            mainEntity: {
              "@type": "ItemList",
              numberOfItems: providers.length,
              itemListElement: providers.map((p, i) => ({
                "@type": "ListItem",
                position: i + 1,
                name: p.name,
                url: absUrl(`/providers/${p.id}`),
              })),
            },
          },
          breadcrumbs([
            ["Home", absUrl("/")],
            ["Providers", absUrl("/providers")],
          ]),
        ]}
      />
      <SiteHeader />
      <main id="main" className="flex-1 mx-auto max-w-[1240px] w-full px-4 sm:px-6 py-10 sm:py-14 grid grid-cols-1 gap-14">
        <header className="grid grid-cols-1 lg:grid-cols-[1.2fr_1fr] gap-8 items-end">
          <div>
            <nav aria-label="Breadcrumb" className="eyebrow mb-4">
              <Link href="/" className="link">Home</Link> / Providers
            </nav>
            <h1 className="h-display text-5xl sm:text-7xl mb-5">
              {providers.length} AI tools.
              <br />
              <span className="hl px-2 -mx-2 inline-block mt-1">One dashboard.</span>
            </h1>
            <p className="text-lg max-w-2xl">
              Tally tracks token usage, API-equivalent cost, real spend and plan limits for every tool below. The agent
              detects them automatically: nothing is enabled unless it is found on your machine or you give it a key, and
              keys never leave the machine.
            </p>
          </div>
          <div className="grid gap-3">
            <p className="label">Install in 30 seconds</p>
            <InstallSteps />
          </div>
        </header>

        <nav aria-label="Provider groups" className="flex flex-wrap gap-2">
          {ordered.map(([group, list]) => (
            <a key={group} href={`#${slug(group)}`} className="btn btn-sm">
              {group} · {list.length}
            </a>
          ))}
        </nav>

        {ordered.map(([group, list]) => (
          <section key={group} aria-labelledby={slug(group)}>
            <h2 id={slug(group)} className="scroll-mt-24 h-section text-3xl sm:text-4xl mb-5 pb-3 border-b-2 border-fg flex items-baseline justify-between gap-4">
              {group}
              <span className="font-mono text-sm font-bold">{list.length}</span>
            </h2>
            <ul className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-[2px] bg-fg border-2 border-fg">
              {list.map((p) => (
                <li key={p.id} className="bg-bg">
                  <Link href={`/providers/${p.id}`} className="block p-4 h-full hover:bg-grid group">
                    <span className="flex items-baseline justify-between gap-3">
                      <span className="h-section text-lg group-hover:underline">{p.name}</span>
                      <span className="font-mono text-[11px] text-muted">{p.id}</span>
                    </span>
                    <span className="block text-[13px] text-muted mt-1 mb-3">{p.kind}</span>
                    <TrackTags p={p} />
                  </Link>
                </li>
              ))}
            </ul>
          </section>
        ))}

        <p className="text-[15px] text-muted">
          Missing a tool? Run <code className="kbd">tally providers</code> to see what was detected on your machine, or{" "}
          <Link href="/docs#providers" className="link">read the provider reference</Link>.
        </p>
      </main>
      <SiteFooter />
    </>
  );
}

function slug(s: string) {
  return s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
}
