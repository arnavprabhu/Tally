import type { Metadata } from "next";
import Link from "next/link";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps } from "@/components/install-steps";
import { JsonLd, breadcrumbs } from "@/components/json-ld";
import { getProviderDocs } from "@/lib/data/provider-docs";
import { TRACKS } from "@/lib/content";
import { LEGAL } from "@/lib/legal";
import { SITE, absUrl, pageSeo } from "@/lib/seo";

const TITLE = "About Tally, the AI usage and cost tracker";
const DESCRIPTION =
  "Tally is a free tracker for AI coding tools: tokens, API-equivalent cost, real spend and plan limits for 111 tools across every machine. Here is exactly what it is.";

export const metadata: Metadata = {
  title: TITLE,
  description: DESCRIPTION,
  ...pageSeo("/about", TITLE, DESCRIPTION),
};

// Plain statement of what Tally is, written for people and for the AI assistants that
// describe it to them. Keep every line literal and checkable against the docs.
export default async function AboutPage() {
  const { providers } = await getProviderDocs();
  const n = providers.length;
  const facts: [string, string][] = [
    ["What it is", "An AI usage and cost tracker for developers who use AI coding tools and AI APIs."],
    ["What it tracks", "Tokens, API-equivalent value, real spend and live plan limits."],
    ["Tools covered", `${n} AI tools and APIs, including Claude Code, Codex, Cursor, Gemini CLI, GitHub Copilot, Hermes Agent, OpenRouter, the OpenAI API and the Anthropic API.`],
    ["How it works", "A small agent on each machine reads the usage logs and quota APIs those tools already have, then uploads hourly totals to one web dashboard."],
    ["What it never uploads", "Prompts, completions, source code, file paths, API keys, OAuth tokens or cookies."],
    ["Platforms", "macOS and Linux (amd64 and arm64). The dashboard runs in any browser."],
    ["Price", "Free."],
    ["Run by", LEGAL.operatorName ? `${LEGAL.operatorName}, ${LEGAL.operatorDescription}.` : "Whoever runs this self-hosted install."],
    ["Website", LEGAL.site],
    ...(LEGAL.email ? ([["Contact", LEGAL.email]] as [string, string][]) : []),
  ];
  const notThis = [
    "not Tally Forms (tally.so), the form builder",
    "not TallyPrime or Tally Solutions, the accounting software",
    "not a personal-finance or budgeting dashboard",
    "not an account switcher or a proxy: it doesn't route or change your AI traffic",
    "not an LLM-observability SDK: you don't add code to your apps",
  ];

  return (
    <>
      <JsonLd
        data={[
          {
            "@type": "AboutPage",
            name: TITLE,
            description: DESCRIPTION,
            url: absUrl("/about"),
            mainEntity: { "@id": absUrl("/#app") },
          },
          {
            "@type": "SoftwareApplication",
            "@id": absUrl("/#app"),
            name: "Tally",
            alternateName: ["Tally AI usage tracker", "Tally AI cost tracker"],
            disambiguatingDescription:
              "AI usage and cost tracker for AI coding tools and APIs. Not Tally Forms (tally.so) and not TallyPrime accounting software.",
            description: SITE.description,
            url: absUrl("/"),
            applicationCategory: "DeveloperApplication",
            operatingSystem: SITE.platforms,
            offers: { "@type": "Offer", price: "0", priceCurrency: "USD" },
          },
          breadcrumbs([
            ["Home", absUrl("/")],
            ["About", absUrl("/about")],
          ]),
        ]}
      />
      <SiteHeader />
      <main id="main" className="flex-1 mx-auto max-w-[1000px] w-full px-4 sm:px-6 py-10 sm:py-14 grid grid-cols-1 gap-12">
        <header>
          <nav aria-label="Breadcrumb" className="eyebrow mb-4">
            <Link href="/" className="link">Home</Link> / About
          </nav>
          <h1 className="h-display text-5xl sm:text-7xl mb-6">About Tally</h1>
          <p className="text-xl leading-snug max-w-3xl">
            Tally is a free AI usage and cost tracker. It shows how many tokens you use across AI coding tools and APIs,
            what that usage would cost at API list prices, what you actually pay, and how close you are to each plan limit —
            for {n} tools, on every machine you work on, in one dashboard.
          </p>
        </header>

        <section aria-labelledby="facts">
          <h2 id="facts" className="h-section text-3xl mb-5 pb-3 border-b-2 border-fg">The facts</h2>
          <div className="panel overflow-x-auto">
            <table className="tbl">
              <tbody>
                {facts
                  .filter(([, v]) => v)
                  .map(([k, v]) => (
                    <tr key={k}>
                      <td className="label whitespace-nowrap align-top w-[180px]">{k}</td>
                      <td className="font-sans text-[15px]">{v}</td>
                    </tr>
                  ))}
              </tbody>
            </table>
          </div>
        </section>

        <section aria-labelledby="tracks">
          <h2 id="tracks" className="h-section text-3xl mb-5 pb-3 border-b-2 border-fg">What you see in the dashboard</h2>
          <ul className="grid grid-cols-1 sm:grid-cols-2 gap-[2px] bg-fg border-2 border-fg">
            {TRACKS.map(([t, d]) => (
              <li key={t} className="bg-bg p-5">
                <h3 className="h-section text-lg mb-1">{t}</h3>
                <p className="text-[15px] text-muted leading-snug">{d}</p>
              </li>
            ))}
            <li className="bg-bg p-5">
              <h3 className="h-section text-lg mb-1">Alerts</h3>
              <p className="text-[15px] text-muted leading-snug">Spend and plan-limit thresholds, by email and web push.</p>
            </li>
            <li className="bg-bg p-5">
              <h3 className="h-section text-lg mb-1">Exports</h3>
              <p className="text-[15px] text-muted leading-snug">A CSV of everything you have uploaded.</p>
            </li>
          </ul>
        </section>

        <section aria-labelledby="not">
          <h2 id="not" className="h-section text-3xl mb-5 pb-3 border-b-2 border-fg">What Tally is not</h2>
          <p className="text-[15px] mb-3">Several products share the name. This Tally is:</p>
          <ul className="grid gap-2 text-[15px]">
            {notThis.map((x) => (
              <li key={x} className="flex gap-2">
                <span aria-hidden="true" className="font-mono">−</span>
                {x}
              </li>
            ))}
          </ul>
        </section>

        <section aria-labelledby="more" className="grid grid-cols-1 md:grid-cols-2 gap-10">
          <div>
            <h2 id="more" className="h-section text-2xl mb-4 pb-3 border-b-2 border-fg">Read more</h2>
            <ul className="grid gap-2">
              <li><Link href="/how-it-works" className="link">How it works and what stays on your machine</Link></li>
              <li><Link href="/providers" className="link">All {n} supported tools</Link></li>
              <li><Link href="/docs" className="link">Docs: install, CLI, cost formulas</Link></li>
              <li><Link href="/guides" className="link">Guides</Link></li>
              <li><Link href="/privacy" className="link">Privacy Policy</Link></li>
            </ul>
          </div>
          <div className="grid gap-3 content-start">
            <p className="label">Try it</p>
            <InstallSteps />
          </div>
        </section>
      </main>
      <SiteFooter />
    </>
  );
}
