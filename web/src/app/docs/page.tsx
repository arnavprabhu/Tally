import type { Metadata } from "next";
import Link from "next/link";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps, appUrl } from "@/components/install-steps";
import { getProviderDocs } from "@/lib/data/provider-docs";

export const metadata: Metadata = {
  title: "Docs",
  description: "Install the Tally agent, CLI reference, how cost is computed, privacy and supported providers.",
};

const TOC = [
  ["install", "Install"],
  ["cli", "CLI commands"],
  ["cost", "How cost is computed"],
  ["limits", "Plan limits"],
  ["privacy", "Privacy"],
  ["providers", "Supported providers"],
];

const COMMANDS: [string, string][] = [
  ["tally login [--server URL]", "Link this machine: opens the browser, shows a code, saves a device token."],
  ["tally logout", "Forget the device token on this machine."],
  ["tally status", "Server, device, last sync and detected providers."],
  ["tally sync [--dry-run] [--provider id]", "Collect and upload once. --dry-run prints the exact JSON payload instead."],
  ["tally daemon", "Sync in a loop (default every 300s, jittered, exponential backoff)."],
  [
    "tally service install | uninstall | status",
    "The installer sets this up for you. Runs the daemon via launchd (macOS), a systemd unit (Linux) or an @reboot cron entry where systemd is unavailable. It idles until you log in.",
  ],
  ["tally providers", "List every provider, whether it was detected and enabled."],
  ["tally providers enable | disable <id>", "Turn a provider on or off."],
  ["tally keys set <provider>", "Store an API key locally (prompted, no echo). Keys never leave the machine."],
  ["tally keys ls | rm <provider>", "List (masked) or remove stored keys."],
  [
    "tally update [--check] [--force]",
    "Install the latest version now. The background service also updates itself once a day (turn off with TALLY_AUTO_UPDATE=0 or \"auto_update\": false in config.json).",
  ],
  ["tally version", "Print the agent version."],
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
                  <td className="font-bold truncate" title={p.id}>{p.id}</td>
                  <td className="max-w-[360px]">
                    <div className="font-sans font-bold text-[14px]">{p.name}</div>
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
        {providers.length} providers · {source === "static" ? "core list" : "generated from the agent docs at build time"}
      </p>
    </>
  );
}

export default function DocsPage() {
  return (
    <>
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
                <p className="font-mono text-sm mb-3 border-2 border-fg p-2">Σ tokens × list price (per model)</p>
                <p className="text-[15px]">
                  What your usage would cost at public API prices — input, output, cache reads and cache writes priced
                  separately from a versioned pricing table (<Link href="/api/pricing" className="link">/api/pricing</Link>).
                  Useful for comparing plans.
                </p>
              </div>
              <div className="inv p-5">
                <p className="font-mono text-[11px] font-bold uppercase tracking-[0.1em] mb-2">Real spend</p>
                <p className="font-mono text-sm mb-3 border-2 border-current p-2">plan $ × 12 ÷ 365 per day + billed API $</p>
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
                  {["Provider & model name", "Token & request counts", "Cost in USD", "Project folder basename", "Hostname, OS, arch", "Hour bucket timestamps", "Plan-limit % and reset time", "Account label, e.g. an email (renamable, hideable)"].map((x) => (
                    <li key={x}>+ {x}</li>
                  ))}
                </ul>
              </div>
              <div className="bg-bg p-5 hatch-faint">
                <p className="label mb-3">Never uploaded</p>
                <ul className="font-mono text-sm grid gap-1.5">
                  {["Prompts or completions", "Source code or diffs", "Full file paths", "API keys", "OAuth tokens", "Browser cookies"].map((x) => (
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
