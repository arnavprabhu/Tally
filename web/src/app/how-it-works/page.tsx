import type { Metadata } from "next";
import Link from "next/link";
import { SiteFooter, SiteHeader } from "@/components/site-chrome";
import { InstallSteps } from "@/components/install-steps";
import { JsonLd, breadcrumbs, faqPage } from "@/components/json-ld";
import { NEVER_UPLOADED, UPLOADED } from "@/lib/content";
import { absUrl, pageSeo } from "@/lib/seo";

const TITLE = "How Tally works: AI usage tracking that never uploads prompts";
const DESCRIPTION =
  "Tally reads your AI tools' local usage logs read-only and uploads only hourly totals. Prompts, code, file paths and keys never leave your machine. See the payload.";

export const metadata: Metadata = {
  title: { absolute: `${TITLE} — Tally` },
  description: DESCRIPTION,
  ...pageSeo("/how-it-works", TITLE, DESCRIPTION),
};

const STEPS: [string, string][] = [
  [
    "Read, never write",
    "The agent opens each tool's own usage records read-only: JSONL session logs (Claude Code, Codex, Gemini CLI), SQLite databases opened with mode=ro (OpenCode, Hermes Agent, UraionCode, Copilot CLI), and the quota or billing endpoints your existing login or key already reaches. OAuth tokens are never refreshed or written.",
  ],
  [
    "Reduce to numbers",
    "Each record is reduced to token counts (input, output, cache read, cache write, reasoning), request counts, cost in USD, the model name and the project folder's basename. Message text is never parsed into the payload.",
  ],
  [
    "Bucket by hour",
    "Numbers are summed into hour buckets per provider, account, model and project. Account ids are hashed into a 16-character key before upload; you choose whether the human label is shown.",
  ],
  [
    "Upload absolute totals",
    "Every few minutes the agent sends the current total of each hour bucket over HTTPS. Because it sends totals, not increments, a retry or a second machine never double counts.",
  ],
];

const SAMPLE = `{
  "agent_version": "0.3.0",
  "device": { "hostname": "work-laptop", "os": "darwin", "arch": "arm64" },
  "accounts": [
    { "provider": "claude", "account_key": "3f9a1c0e8b7d2a64", "label": "you@example.com",
      "plan_name": "Max 5x", "billing_mode": "subscription" }
  ],
  "usage": [
    { "provider": "claude", "account_key": "3f9a1c0e8b7d2a64", "model": "claude-sonnet-4-5",
      "project": "acme-api", "hour": "2026-10-27T14:00:00Z", "source": "local_log",
      "input_tokens": 18240, "output_tokens": 9312, "cache_read_tokens": 1204550,
      "cache_write_tokens": 48211, "reasoning_tokens": 0, "requests": 41, "cost_usd": 0.97 }
  ],
  "limits": [
    { "provider": "claude", "account_key": "3f9a1c0e8b7d2a64", "window": "session",
      "label": "5-hour session", "used_percent": 38, "unit": "percent",
      "resets_at": "2026-10-27T18:20:00Z" }
  ]
}`;

const FAQ: [string, string][] = [
  [
    "Does Tally upload my prompts or source code?",
    "No. The upload contains only token and request counts, cost in USD, model names, the project folder's basename, hostname and OS, hour timestamps, plan-limit percentages with reset times, and an account label you can rename or hide. Prompts, completions, code, diffs, full file paths, API keys, OAuth tokens and cookies are never uploaded.",
  ],
  [
    "How can I check what is sent?",
    "Run tally sync --dry-run. It prints the exact JSON payload the agent would upload, without uploading it. Add --provider <id> to see one tool.",
  ],
  [
    "Where are my API keys stored?",
    "In the agent's local config file, ~/.config/tally/config.json, with file mode 0600. Keys are used on the machine to call billing APIs and are never sent to Tally.",
  ],
  [
    "How is the machine authenticated?",
    "tally login uses a device code that you approve in the browser. The machine receives a device token; the server stores only its SHA-256 hash. tally logout revokes it, and you can revoke any machine from the dashboard.",
  ],
  [
    "How are agent updates protected?",
    "Releases are signed with an offline ed25519 key. The agent verifies the signature and the binary's SHA-256 before replacing itself, and never runs a downloaded script.",
  ],
  [
    "Can I delete my data?",
    "Yes. Deleting your account in Settings removes everything from the live database immediately; database recovery copies expire within 30 days.",
  ],
];

export default function HowItWorksPage() {
  return (
    <>
      <JsonLd
        data={[
          {
            "@type": "TechArticle",
            headline: TITLE,
            description: DESCRIPTION,
            url: absUrl("/how-it-works"),
            about: { "@id": absUrl("/#app") },
          },
          breadcrumbs([
            ["Home", absUrl("/")],
            ["How it works", absUrl("/how-it-works")],
          ]),
          faqPage(FAQ),
        ]}
      />
      <SiteHeader />
      <main id="main" className="flex-1 mx-auto max-w-[1240px] w-full px-4 sm:px-6 py-10 sm:py-14 grid grid-cols-1 gap-14">
        <header className="max-w-4xl">
          <nav aria-label="Breadcrumb" className="eyebrow mb-4">
            <Link href="/" className="link">Home</Link> / How it works
          </nav>
          <h1 className="h-display text-5xl sm:text-7xl mb-6">
            Totals out.
            <br />
            <span className="hl px-2 -mx-2 inline-block mt-1">Content stays.</span>
          </h1>
          <p className="text-xl leading-snug">
            Tally is an AI usage tracker that never uploads your prompts or code. A small agent on each machine reads the
            usage your AI tools already record, read-only, and uploads only hourly totals — token counts, cost and plan-limit
            percentages — to your dashboard. You can print every byte it would send with{" "}
            <code className="kbd">tally sync --dry-run</code>.
          </p>
        </header>

        <section aria-labelledby="steps">
          <h2 id="steps" className="h-section text-3xl sm:text-4xl mb-5 pb-3 border-b-2 border-fg">What the agent does</h2>
          <ol className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-[2px] bg-fg border-2 border-fg">
            {STEPS.map(([t, d], i) => (
              <li key={t} className="bg-bg p-5">
                <div className="font-mono text-xs font-bold mb-4">{String(i + 1).padStart(2, "0")}</div>
                <h3 className="h-section text-xl mb-2">{t}</h3>
                <p className="text-[15px] leading-snug text-muted">{d}</p>
              </li>
            ))}
          </ol>
        </section>

        <section aria-labelledby="fields" className="grid grid-cols-1 lg:grid-cols-2 gap-10">
          <div>
            <h2 id="fields" className="h-section text-3xl mb-5 pb-3 border-b-2 border-fg">Field by field</h2>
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
            <p className="text-[15px] mt-4">
              The server enforces it too: project names are cut to their last path segment on arrival, so even a buggy agent
              could not store a full path.
            </p>
          </div>
          <div className="min-w-0">
            <h2 className="h-section text-3xl mb-5 pb-3 border-b-2 border-fg">An example upload</h2>
            <pre className="panel-flat p-4 overflow-x-auto font-mono text-[12px] leading-relaxed">{SAMPLE}</pre>
            <p className="text-[13px] text-muted mt-2">
              Illustrative values. That is the whole format — there is no field for text content.
            </p>
          </div>
        </section>

        <section aria-labelledby="machines">
          <h2 id="machines" className="h-section text-3xl mb-5 pb-3 border-b-2 border-fg">Every machine, one view</h2>
          <p className="text-[15px] max-w-3xl">
            Install the agent on each laptop, desktop, server or VM. Each one uploads its own buckets; the dashboard adds
            them up by provider, account, model, project and machine. The same account seen from two machines becomes one
            account, and usage that a vendor reports account-wide (billing APIs, Cursor usage events) is kept once per
            account however many machines report it. See{" "}
            <Link href="/guides" className="link">the guides</Link> for walkthroughs.
          </p>
        </section>

        <section aria-labelledby="faq">
          <h2 id="faq" className="h-section text-3xl sm:text-4xl mb-5 pb-3 border-b-2 border-fg">Privacy &amp; security FAQ</h2>
          <div className="grid gap-[2px] bg-fg border-2 border-fg">
            {FAQ.map(([q, a]) => (
              <details key={q} className="bg-bg group" open>
                <summary className="cursor-pointer p-4 font-bold text-[17px] list-none flex justify-between gap-4">
                  <h3>{q}</h3>
                  <span aria-hidden="true" className="font-mono group-open:rotate-45 transition-transform">+</span>
                </summary>
                <p className="px-4 pb-4 text-[15px] leading-relaxed max-w-[900px]">{a}</p>
              </details>
            ))}
          </div>
          <p className="text-[15px] mt-4">
            Full legal details are in the <Link href="/privacy" className="link">Privacy Policy</Link>.
          </p>
        </section>

        <section className="grid grid-cols-1 lg:grid-cols-2 gap-8 items-center">
          <h2 className="h-display text-4xl sm:text-5xl">Check the payload yourself.</h2>
          <InstallSteps />
        </section>
      </main>
      <SiteFooter />
    </>
  );
}
