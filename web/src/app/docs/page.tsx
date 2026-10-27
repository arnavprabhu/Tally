import type { Metadata } from "next";
import { pageSeo } from "@/lib/seo";
import Link from "next/link";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps, appUrl } from "@/components/install-steps";
import { getProviderDocs } from "@/lib/data/provider-docs";
import { COMMANDS, COST_FORMULAS, NEVER_UPLOADED, UPLOADED } from "@/lib/content";
import { JsonLd, breadcrumbs } from "@/components/json-ld";
import { absUrl, installCommandFor } from "@/lib/seo";
import { RELEASE_PUBLIC_KEYS } from "@/lib/release-keys";

const TITLE = "Docs: install, CLI, cost & privacy";
const DESCRIPTION =
  "Install the Tally agent on macOS or Linux, full CLI reference, how API-equivalent value and real spend are computed, plan limits, privacy and all supported AI tools.";

export const metadata: Metadata = {
  title: TITLE,
  description: DESCRIPTION,
  ...pageSeo("/docs", TITLE, DESCRIPTION),
};

const TOC = [
  ["install", "Install"],
  ["cli", "CLI commands"],
  ["cost", "How cost is computed"],
  ["limits", "Plan limits"],
  ["privacy", "Privacy"],
  ["providers", "Supported providers"],
];


function H2({ id, n, children }: { id: string; n: string; children: React.ReactNode }) {
  return (
    <h2 id={id} className="scroll-mt-24 flex items-baseline gap-4 mb-5 pb-3 border-b-2 border-fg">
      <span className="font-mono text-sm font-bold">{n}</span>
      <span className="h-section text-3xl sm:text-4xl">{children}</span>
    </h2>
  );
}

async function ProvidersTable() {
  const { source, providers } = await getProviderDocs();
  const groups = new Map<string, typeof providers>();
  for (const p of providers) {
    const g = groups.get(p.group) ?? [];
    g.push(p);
    groups.set(p.group, g);
  }
  return (
    <>
      <div className="panel overflow-x-auto">
        <table className="tbl table-fixed min-w-[640px]">
          <colgroup>
            <col className="w-[18%]" />
            <col className="w-[44%]" />
            <col className="w-[22%]" />
            <col className="w-[16%]" />
          </colgroup>
          <thead>
            <tr>
              <th scope="col">ID</th>
              <th scope="col">Provider</th>
              <th scope="col">Source</th>
              <th scope="col">Status</th>
            </tr>
          </thead>
          {[...groups.entries()].map(([group, list]) => (
            <tbody key={group}>
              <tr>
                <th scope="colgroup" colSpan={4} className="!text-fg !bg-grid !border-b-2 !border-t-2 border-fg">
                  {group} · {list.length}
                </th>
              </tr>
              {list.map((p) => (
                <tr key={p.id}>
                  <td className="font-bold truncate" title={p.id}>
                    <Link href={`/providers/${p.id}`} className="link">{p.id}</Link>
                  </td>
                  <td className="max-w-[360px]">
                    <Link href={`/providers/${p.id}`} className="block font-sans font-bold text-[14px] hover:underline">{p.name}</Link>
                    {p.summary && (
                      <div className="text-[11px] text-muted truncate" title={p.summary}>
                        {p.summary}
                      </div>
                    )}
                  </td>
                  <td className="text-xs">{p.kind}</td>
                  <td>
                    {p.status && (
                      <span className={`tag ${p.status === "implemented" ? "tag-solid" : p.status === "partial" ? "" : "tag-muted"}`}>
                        {p.status === "manual-credential" ? "manual cred" : p.status}
                      </span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          ))}
        </table>
      </div>
      <p className="eyebrow mt-3">
        {providers.length} providers · {source === "static" ? "core list" : "generated from the agent docs at build time"} ·{" "}
        <Link href="/providers" className="link">browse by tool</Link>
      </p>
    </>
  );
}

export default function DocsPage() {
  return (
    <>
      <JsonLd
        data={[
          {
            "@type": "TechArticle",
            headline: "Tally documentation",
            description: DESCRIPTION,
            url: absUrl("/docs"),
            about: { "@type": "SoftwareApplication", name: "Tally", url: absUrl("/") },
            proficiencyLevel: "Beginner",
          },
          {
            "@type": "HowTo",
            name: "Install Tally and start tracking AI usage",
            totalTime: "PT1M",
            tool: [{ "@type": "HowToTool", name: "Terminal (macOS or Linux)" }],
            step: [
              { "@type": "HowToStep", name: "Install the agent", text: `Run: ${installCommandFor()}` },
              { "@type": "HowToStep", name: "Link the machine", text: "Run tally login and approve the code in your browser." },
              { "@type": "HowToStep", name: "Check detection", text: "Run tally status or tally providers to see detected tools." },
            ],
          },
          breadcrumbs([
            ["Home", absUrl("/")],
            ["Docs", absUrl("/docs")],
          ]),
        ]}
      />
      <SiteHeader />
      <div className="mx-auto max-w-[1240px] w-full px-4 sm:px-6 grid grid-cols-1 lg:grid-cols-[220px_minmax(0,1fr)] gap-10 py-10 sm:py-14">
        <aside className="lg:sticky lg:top-24 self-start">
          <p className="eyebrow mb-3">Documentation</p>
          <nav aria-label="On this page" className="panel-flat">
            <ol>
              {TOC.map(([id, label], i) => (
                <li key={id} className="border-b-2 border-fg last:border-b-0">
                  <a href={`#${id}`} className="flex gap-3 px-3 h-10 items-center font-mono text-xs font-bold uppercase tracking-wider hover:bg-fg hover:text-bg">
                    <span className="text-muted">{String(i + 1).padStart(2, "0")}</span>
                    {label}
                  </a>
                </li>
              ))}
            </ol>
          </nav>
        </aside>

        <main id="main" className="min-w-0 grid grid-cols-1 gap-16 max-w-[900px]">
          <header>
            <h1 className="h-display text-6xl sm:text-8xl mb-4">Docs</h1>
            <p className="text-lg max-w-2xl">
              Tally is a tiny agent plus a dashboard. The agent reads usage your AI tools already record, prices it, and
              uploads hourly totals. Here is everything it does.
            </p>
          </header>

          <section>
            <H2 id="install" n="01">Install</H2>
            <InstallSteps />
            <div className="mt-5 grid gap-3 text-[15px]">
              <p>
                The installer detects your OS and CPU, downloads a single static binary from{" "}
                <code className="kbd">{appUrl()}/downloads</code> and puts it in <code>~/.local/bin</code> (or{" "}
                <code>/usr/local/bin</code> if writable). No root, no runtime.
              </p>
              <p>
                <code className="kbd">tally login</code> uses a device code: approve the code at{" "}
                <Link href="/device" className="link">/device</Link> and the machine appears under{" "}
                <Link href="/dashboard/machines" className="link">Machines</Link>.
              </p>
              <p className="text-muted">
                Config lives in <code>~/.config/tally/config.json</code> (0600), state and logs in{" "}
                <code>~/.local/state/tally/</code>. XDG_CONFIG_HOME, XDG_STATE_HOME, TALLY_SERVER and TALLY_TOKEN are
                respected.
              </p>
              <div className="panel-flat p-4 grid gap-2" id="verify">
                <p className="label">Release signing key</p>
                <p className="text-[14px]">
                  Every release manifest (<code>/downloads/release.txt</code>, listing each binary&apos;s sha256) is
                  signed offline with this ed25519 key. The agent&apos;s updater only installs releases it verifies, and
                  the installer checks the downloaded binary against the manifest. To check a release yourself with
                  OpenSSL 3:
                </p>
                {RELEASE_PUBLIC_KEYS.map((k) => (
                  <code key={k} className="kbd break-all">{k}</code>
                ))}
                <pre className="cmd overflow-x-auto text-[12px]">{`curl -fsSLO ${appUrl()}/downloads/release.txt
curl -fsSL ${appUrl()}/downloads/release.txt.sig | openssl base64 -d -A > release.sig
printf '%s\\n' '-----BEGIN PUBLIC KEY-----' 'MCowBQYDK2VwAyEA${RELEASE_PUBLIC_KEYS[0]}' '-----END PUBLIC KEY-----' > tally-release.pem
openssl pkeyutl -verify -pubin -inkey tally-release.pem -rawin -in release.txt -sigfile release.sig
shasum -a 256 ~/.local/bin/tally   # compare with your platform's line in release.txt`}</pre>
              </div>
            </div>
          </section>

          <section>
            <H2 id="cli" n="02">CLI commands</H2>
            <div className="panel overflow-x-auto">
              <table className="tbl">
                <tbody>
                  {COMMANDS.map(([c, d]) => (
                    <tr key={c}>
                      <td className="font-bold whitespace-nowrap align-top">{c}</td>
                      <td className="text-muted font-sans text-[14px]">{d}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>

          <section>
            <H2 id="cost" n="03">How cost is computed</H2>
            <div className="grid md:grid-cols-2 gap-[2px] bg-fg border-2 border-fg shadow-hard mb-5">
              <div className="bg-bg p-5">
                <p className="label mb-2">API-equivalent value</p>
                <p className="font-mono text-sm mb-3 border-2 border-fg p-2">{COST_FORMULAS.apiValue}</p>
                <p className="text-[15px]">
                  What your usage would cost at public API prices — input, output, cache reads and cache writes priced
                  separately from a versioned pricing table (<Link href="/api/pricing" className="link">/api/pricing</Link>).
                  Useful for comparing plans.
                </p>
              </div>
              <div className="inv p-5">
                <p className="font-mono text-[11px] font-bold uppercase tracking-[0.1em] mb-2">Real spend</p>
                <p className="font-mono text-sm mb-3 border-2 border-current p-2">{COST_FORMULAS.realSpend}</p>
                <p className="text-[15px]">
                  Subscriptions are prorated per day. API-billed accounts use actual billed dollars where the provider
                  reports them, otherwise the API-equivalent estimate. Free accounts count as $0.
                </p>
              </div>
            </div>
            <p className="text-[15px]">
              <strong>Value multiplier</strong> = API-equivalent value ÷ real spend. A Max plan at 12× means you used
              twelve times its price in API terms. Set plan prices and billing modes on{" "}
              <Link href="/dashboard/accounts" className="link">Accounts</Link>; your edits are never overwritten.
            </p>
          </section>

          <section>
            <H2 id="limits" n="04">Plan limits</H2>
            <p className="text-[15px]">
              Where providers expose them, the agent reports quota windows — Claude&apos;s 5-hour session and weekly
              windows, Codex primary/secondary limits, Cursor&apos;s monthly requests, API credit balances — as a percent
              used plus the reset time. The dashboard counts down to each reset, keeps 30 days of history and can alert you
              at any threshold.
            </p>
          </section>

          <section>
            <H2 id="privacy" n="05">Privacy</H2>
            <div className="grid sm:grid-cols-2 gap-[2px] bg-fg border-2 border-fg mb-5">
              <div className="bg-bg p-5">
                <p className="label mb-3">Uploaded</p>
                <ul className="font-mono text-sm grid gap-1.5">
                  {UPLOADED.map((x) => (
                    <li key={x}>+ {x}</li>
                  ))}
                </ul>
              </div>
              <div className="bg-bg p-5 hatch-faint">
                <p className="label mb-3">Never uploaded</p>
                <ul className="font-mono text-sm grid gap-1.5">
                  {NEVER_UPLOADED.map((x) => (
                    <li key={x} className="line-through decoration-2">{x}</li>
                  ))}
                </ul>
              </div>
            </div>
            <p className="text-[15px]">
              API keys stay in the agent&apos;s local config. Device tokens are stored server-side only as SHA-256 hashes.
              Run <code className="kbd">tally sync --dry-run</code> to see the exact payload. Delete your account any time
              from Settings: everything is removed from the live database immediately (database recovery copies expire
              within 30 days). Full details in the{" "}
              <Link href="/privacy" className="link">
                Privacy Policy
              </Link>
              .
            </p>
          </section>

          <section>
            <H2 id="providers" n="06">Supported providers</H2>
            <ProvidersTable />
          </section>
        </main>
      </div>
      <SiteFooter />
    </>
  );
}
