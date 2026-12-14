import Link from "next/link";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps } from "@/components/install-steps";
import { StackedBars } from "@/components/charts/stacked-bars";
import { Meter } from "@/components/charts/meter";
import { fmtUsd } from "@/lib/data/format";
import type { Metadata } from "next";
import { JsonLd, faqPage } from "@/components/json-ld";
import { RichText, plainText } from "@/components/rich-text";
import { getProviderDocs } from "@/lib/data/provider-docs";
import { FEATURED_PROVIDERS, TRACKS, homeFaq } from "@/lib/content";
import { LEGAL } from "@/lib/legal";
import { SITE, absUrl, installCommandFor, pageSeo } from "@/lib/seo";

export const metadata: Metadata = {
  title: { absolute: SITE.title },
  description: SITE.description,
  ...pageSeo("/", undefined, SITE.shortDescription),
};

// Hero preview: a fixed, realistic two weeks for a heavy multi-tool user (Claude Max
// doing most of the work, Hermes Agent over API + subscriptions, Cursor, SuperGrok,
// Codex, Pi). Static data → static prerender.
const DEMO_DAYS = Array.from({ length: 14 }, (_, i) => `2026-10-${String(14 + i).padStart(2, "0")}`);
const DEMO_SERIES = [
  { key: "claude", label: "Claude", index: 0, total: 0 },
  { key: "hermes", label: "Hermes", index: 1, total: 0 },
  { key: "cursor", label: "Cursor", index: 2, total: 0 },
  { key: "grok", label: "Grok", index: 3, total: 0 },
  { key: "codex", label: "Codex", index: 4, total: 0 },
  { key: "pi", label: "Pi", index: 5, total: 0 },
];
// [claude, hermes, cursor, grok, codex, pi] API-equivalent $ per day
const DEMO_VALUES = [
  [112.4, 0, 3.1, 0, 0, 0.42],
  [158.2, 0, 2.4, 0, 0, 0],
  [227.9, 4.1, 3.2, 0, 0, 0.18],
  [84.3, 0, 3.4, 0, 1.9, 0],
  [151.6, 6.2, 4.3, 0, 0, 0],
  [71.8, 0, 6.9, 0, 0, 0],
  [18.4, 0, 7.2, 0, 0, 0.31],
  [115.2, 0, 33.1, 0, 4.8, 0],
  [39.3, 0, 6.1, 0, 0, 0.2],
  [48.1, 2.3, 4.4, 0, 0, 0],
  [77.4, 0, 2.2, 0, 5.1, 0],
  [270.8, 0, 9.3, 0, 10.9, 0],
  [160.2, 133.4, 9.1, 5.8, 2.2, 0],
  [57.9, 182.3, 54.6, 135.9, 3.1, 0],
];
DEMO_SERIES.forEach((s, si) => (s.total = DEMO_VALUES.reduce((a, r) => a + r[si], 0)));
const DEMO_API = DEMO_SERIES.reduce((a, s) => a + s.total, 0);
// Subscriptions prorated over 14 days (Claude Max 5x, ChatGPT Plus, SuperGrok, Cursor Pro,
// ClinePass) plus pay-per-token API billed through Hermes.
const DEMO_REAL = 84.0 + 131.6;
const fmtShort = (n: number) => fmtUsd(n, { compact: true });


export default async function Home() {
  const { providers } = await getProviderDocs();
  const count = providers.length;
  const install = installCommandFor();
  const faq = homeFaq(count, install);
  const featured = FEATURED_PROVIDERS.map((id) => providers.find((p) => p.id === id)).filter(
    (p): p is NonNullable<typeof p> => Boolean(p),
  );
  return (
    <>
      <JsonLd
        data={[
          {
            "@type": "Organization",
            "@id": absUrl("/#org"),
            name: "Tally",
            url: absUrl("/"),
            logo: absUrl("/icon.svg"),
            ...(LEGAL.email ? { email: LEGAL.email } : {}),
            ...(LEGAL.operatorName ? { founder: { "@type": "Person", name: LEGAL.operatorName } } : {}),
          },
          {
            "@type": "WebSite",
            "@id": absUrl("/#website"),
            name: "Tally",
            url: absUrl("/"),
            description: SITE.shortDescription,
            publisher: { "@id": absUrl("/#org") },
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
            applicationSubCategory: "AI usage and cost tracking",
            operatingSystem: SITE.platforms,
            installUrl: absUrl("/install.sh"),
            downloadUrl: absUrl("/docs#install"),
            softwareHelp: { "@type": "CreativeWork", url: absUrl("/docs") },
            offers: { "@type": "Offer", price: "0", priceCurrency: "USD" },
            publisher: { "@id": absUrl("/#org") },
            featureList: [
              ...TRACKS.map(([t, d]) => `${t}: ${d}`),
              `Supports ${count} AI tools and APIs`,
              "Spend and plan-limit alerts by email and web push",
              "CSV export",
            ],
          },
          faqPage(faq.map(([q, a]) => [q, plainText(a)])),
        ]}
      />
      <SiteHeader />
      <main id="main" className="flex-1">
        {/* HERO */}
        <section className="rule-b">
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 grid grid-cols-1 lg:grid-cols-[1.15fr_1fr] gap-0">
            <div className="py-12 sm:py-16 lg:pr-10 lg:border-r-2 border-fg">
              <h1>
                <span className="eyebrow block mb-5">
                  <span className="inline-block w-2 h-2 bg-accent mr-2 align-middle blink" aria-hidden="true" />
                  AI usage & cost tracker · Claude Code, Codex, Cursor + {count - 3} more
                  <span className="sr-only">: </span>
                </span>
                <span className="block h-display text-[46px] sm:text-[76px] lg:text-[64px] xl:text-[80px]">
                Every token.
                <br />
                Every dollar.
                <br />
                <span className="hl px-2 -mx-2 inline-block mt-1">Every machine.</span>
                </span>
              </h1>
              <p className="mt-8 max-w-xl text-lg leading-snug">
                Tally runs quietly on each of your machines, reads the usage your AI tools already log, and
                syncs only the numbers to one dashboard: tokens, API-equivalent value, real spend and live
                plan limits.
              </p>
              <div className="mt-8 flex flex-wrap gap-3">
                <Link href="/dashboard" className="btn btn-primary">
                  Open dashboard
                </Link>
                <Link href="/docs" className="btn">
                  Read the docs
                </Link>
              </div>
            </div>
            <div className="py-12 sm:py-16 lg:pl-10 flex flex-col justify-center gap-5">
              <p className="label">Install in 30 seconds</p>
              <InstallSteps />
              <p className="eyebrow">Single static binary · no root · open pricing table</p>
            </div>
          </div>
        </section>

        {/* PREVIEW */}
        <section className="rule-b">
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-12 sm:py-16">
            <div className="panel">
              <div className="panel-head">
                <span className="label">Preview · Last 14 days · API-equivalent value</span>
                <span className="tag">Demo data</span>
              </div>
              <div className="grid grid-cols-2 md:grid-cols-4 gap-[2px] bg-fg border-b-2 border-fg">
                {[
                  ["Real spend", fmtUsd(DEMO_REAL)],
                  ["API-equiv value", fmtUsd(DEMO_API)],
                  ["Tokens", "4.6B"],
                  ["Value multiplier", (DEMO_API / DEMO_REAL).toFixed(1) + "×"],
                ].map(([k, v]) => (
                  <div
                    key={k}
                    className="p-4 bg-bg"
                  >
                    <div className="eyebrow">{k}</div>
                    <div className="font-mono font-extrabold text-3xl sm:text-4xl tracking-tight mt-1 tabular-nums">{v}</div>
                  </div>
                ))}
              </div>
              <div className="p-4 sm:p-5">
                <StackedBars
                  title="Demo spend by day"
                  buckets={DEMO_DAYS}
                  granularity="day"
                  series={DEMO_SERIES}
                  values={DEMO_VALUES}
                  format={fmtShort}
                  currentBucket={DEMO_DAYS[DEMO_DAYS.length - 1]}
                  legend
                />
                <div className="mt-5 grid lg:grid-cols-3 gap-x-8 gap-y-4">
                  {(
                    [
                      ["Claude · weekly", 38, "resets 3D 04H"],
                      ["Cursor · monthly", 74, "resets 12D"],
                      ["Grok · weekly", 93, "resets 1D 06H"],
                    ] as const
                  ).map(([name, pct, reset]) => (
                    <div key={name} className="grid gap-2">
                      <div className="flex justify-between gap-3 font-mono text-xs">
                        <span className="uppercase font-bold">{name}</span>
                        <span>
                          {pct}% · {reset}
                        </span>
                      </div>
                      <Meter percent={pct} label={`${name} window`} size="sm" />
                    </div>
                  ))}
                </div>
              </div>
            </div>
          </div>
        </section>

        {/* WHAT IT TRACKS */}
        <section className="rule-b">
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-12 sm:py-16">
            <div className="flex items-end justify-between gap-6 mb-8">
              <h2 className="h-section text-4xl sm:text-5xl">What it tracks</h2>
              <span className="eyebrow hidden sm:block">06 metrics</span>
            </div>
            <div className="grid sm:grid-cols-2 lg:grid-cols-3 gap-[2px] bg-fg border-2 border-fg shadow-hard">
              {TRACKS.map(([t, d], i) => (
                <div
                  key={t}
                  className="p-5 bg-bg"
                >
                  <div className="font-mono text-xs font-bold mb-6">{String(i + 1).padStart(2, "0")}</div>
                  <h3 className="h-section text-xl mb-2">{t}</h3>
                  <p className="text-[15px] leading-snug text-muted">{d}</p>
                </div>
              ))}
            </div>
          </div>
        </section>

        {/* WORKS WITH */}
        <section className="rule-b" aria-labelledby="works-with">
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-12 sm:py-16">
            <div className="flex items-end justify-between gap-6 mb-8">
              <h2 id="works-with" className="h-section text-4xl sm:text-5xl">Works with {count} AI tools</h2>
              <Link href="/providers" className="eyebrow link hidden sm:block">
                All providers →
              </Link>
            </div>
            <ul className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 gap-[2px] bg-fg border-2 border-fg">
              {featured.map((p) => (
                <li key={p.id} className="bg-bg">
                  <Link href={`/providers/${p.id}`} className="flex items-center justify-between gap-3 p-4 h-full hover:bg-fg hover:text-bg">
                    <span className="font-bold">{p.name}</span>
                    <span aria-hidden="true" className="font-mono text-xs">→</span>
                  </Link>
                </li>
              ))}
            </ul>
            <p className="mt-5 text-[15px] text-muted max-w-3xl">
              Coding agents, IDEs, subscriptions and billing APIs — detected automatically. Nothing is enabled unless it is
              found on your machine or you give it a key.{" "}
              <Link href="/providers" className="link">
                See all {count}
              </Link>
              .
            </p>
          </div>
        </section>

        {/* PRIVACY */}
        <section className="rule-b inv">
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-12 sm:py-16 grid lg:grid-cols-[1fr_1.4fr] gap-10">
            <div>
              <p className="font-mono text-xs uppercase tracking-[0.14em] opacity-70 mb-4">Privacy promise</p>
              <h2 className="h-display text-5xl sm:text-6xl">Totals out.
                <br />
                Content stays.
              </h2>
              <p className="mt-6 text-lg leading-snug max-w-md">
                Prompts, code and keys never leave your machine. The agent uploads hourly totals plus a few labels
                (hostname, project folder name, account label) — and you can read every byte with <code className="font-mono border-[1.5px] border-current px-1">tally sync --dry-run</code>.
              </p>
            </div>
            <div className="grid sm:grid-cols-2 border-2 border-current">
              <div className="p-5 border-b-2 sm:border-b-0 sm:border-r-2 border-current">
                <p className="font-mono text-xs font-bold uppercase tracking-widest mb-4">↑ Leaves your machine</p>
                <ul className="font-mono text-sm space-y-2">
                  {["Token counts", "Request counts", "Cost (USD)", "Model name", "Project folder name", "Hostname", "Hour bucket", "Plan limit %", "Account label (may be an email)"].map((x) => (
                    <li key={x} className="flex gap-2"><span aria-hidden="true">+</span>{x}</li>
                  ))}
                </ul>
              </div>
              <div className="p-5">
                <p className="font-mono text-xs font-bold uppercase tracking-widest mb-4">✕ Never leaves</p>
                <ul className="font-mono text-sm space-y-2">
                  {["Prompts", "Completions", "Source code", "File paths", "API keys", "OAuth tokens", "Cookies"].map((x) => (
                    <li key={x} className="flex gap-2 line-through decoration-2"><span aria-hidden="true" className="no-underline">−</span>{x}</li>
                  ))}
                </ul>
              </div>
            </div>
          </div>
        </section>

        {/* FAQ */}
        <section className="rule-b" aria-labelledby="faq">
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-12 sm:py-16 grid grid-cols-1 lg:grid-cols-[1fr_2fr] gap-10">
            <div>
              <h2 id="faq" className="h-section text-4xl sm:text-5xl">Questions</h2>
              <p className="mt-4 text-[15px] text-muted">
                More in the <Link href="/docs" className="link">docs</Link> and{" "}
                <Link href="/guides" className="link">guides</Link>.
              </p>
            </div>
            <div className="grid gap-[2px] bg-fg border-2 border-fg">
              {faq.map(([q, a], i) => (
                <details key={q} className="bg-bg group" open={i < 2}>
                  <summary className="cursor-pointer p-4 font-bold text-[17px] list-none flex justify-between gap-4">
                    <h3>{q}</h3>
                    <span aria-hidden="true" className="font-mono group-open:rotate-45 transition-transform">+</span>
                  </summary>
                  <p className="px-4 pb-4 text-[15px] leading-relaxed">
                    <RichText text={a} />
                  </p>
                </details>
              ))}
            </div>
          </div>
        </section>

        {/* CTA */}
        <section>
          <div className="mx-auto max-w-[1240px] px-4 sm:px-6 py-14 sm:py-20 flex flex-col md:flex-row md:items-center justify-between gap-8">
            <h2 className="h-display text-5xl sm:text-7xl">Know your number.</h2>
            <div className="flex flex-wrap gap-3">
              <Link href="/dashboard" className="btn btn-primary !min-h-14 !px-8 !text-sm">
                Open dashboard →
              </Link>
            </div>
          </div>
        </section>
      </main>
      <SiteFooter />
    </>
  );
}
