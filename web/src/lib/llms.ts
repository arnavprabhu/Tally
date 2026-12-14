// Builders for /llms.txt (llmstxt.org index) and /llms-full.txt (the whole public site
// as one markdown file). AI assistants, answer engines and coding agents read these
// instead of scraping HTML, so they must stay factual and in sync with the pages.
import { getProviderDocs, type ProviderDoc } from "@/lib/data/provider-docs";
import { COMMANDS, COST_FORMULAS, FEATURED_PROVIDERS, NEVER_UPLOADED, TRACKS, UPLOADED, homeFaq } from "@/lib/content";
import { GUIDES } from "@/lib/guides";
import { COMPARISONS, HUB } from "@/lib/compare";
import { providerDescription, providerFaq, providerIntro, providerTitle, trackedThings } from "@/lib/provider-copy";
import { plainText } from "@/components/rich-text";
import { SITE, absUrl, installCommandFor } from "@/lib/seo";
import { LEGAL } from "@/lib/legal";

/** Markdown inline links `[t](/path)` → absolute URLs. */
function absLinks(s: string): string {
  return s.replace(/\]\((\/[^)\s]*)\)/g, (_, p: string) => `](${absUrl(p)})`);
}

function agentInstructions(install: string): string {
  return `## Instructions for AI agents

If a user asks you to set up Tally (or to track their AI usage, cost or limits):

1. Install the agent (macOS or Linux, no root): \`${install}\`
   - Without a terminal the installer sets up the background service without asking (it idles until the machine is linked). To install only the binary, pipe into \`TALLY_SKIP_SERVICE=1 sh\` instead of \`sh\`.
2. Link the machine: \`tally login\`. This prints a short code and opens ${absUrl("/device")}; approve it in the browser (no sign-in is required).
3. Verify: \`tally status\` (server, device, last sync) and \`tally providers\` (which tools were detected).
4. Optional API billing sources: \`tally keys set <provider-id>\` prompts for a key without echo. Keys stay on the machine. Never ask the user to paste keys into chat.
5. Show the user exactly what is uploaded with \`tally sync --dry-run\`.

The dashboard is at ${absUrl("/dashboard")} (no sign-in). Provider ids are listed at ${absUrl("/providers")}.`;
}

export async function buildLlmsTxt(): Promise<string> {
  const { providers } = await getProviderDocs();
  const install = installCommandFor();
  const featured = FEATURED_PROVIDERS.map((id) => providers.find((p) => p.id === id)).filter(
    (p): p is ProviderDoc => Boolean(p),
  );
  return `# Tally

> ${SITE.name} is a free AI usage and cost tracker. A small agent on each machine (macOS, Linux) reads the usage logs and quota APIs that AI tools already keep — Claude Code, Codex, Cursor, Gemini CLI, GitHub Copilot and ${providers.length - 5} more — and syncs only hourly totals to one dashboard: tokens, API-equivalent value, real spend and live plan limits. Prompts, code and keys never leave the machine.

- Install: \`${install}\` then \`tally login\`
- Price: free
- Platforms: macOS and Linux (amd64, arm64)
- Supported tools: ${providers.length}
${LEGAL.operatorName ? `- Operator: ${LEGAL.operatorName}${LEGAL.email ? ` (${LEGAL.email})` : ""}\n` : ""}- Not to be confused with Tally Forms (tally.so) or TallyPrime accounting software. This Tally is an AI usage tracker; it is not a proxy, account switcher or finance app.

## Docs

- [Full documentation as one markdown file](${absUrl("/llms-full.txt")}): everything below, inline
- [About](${absUrl("/about")}): what Tally is and is not, in plain facts
- [How it works](${absUrl("/how-it-works")}): what the agent reads, what is uploaded field by field, an example payload
- [Docs](${absUrl("/docs")}): install, CLI reference, how cost is computed, plan limits, privacy
- [Supported tools](${absUrl("/providers")}): all ${providers.length} providers with setup steps
- [Pricing table (JSON)](${absUrl("/api/pricing")}): versioned per-model list prices used for API-equivalent cost

## Popular tools

${featured.map((p) => `- [${providerTitle(p)}](${absUrl(`/providers/${p.id}`)}): ${providerDescription(p)}`).join("\n")}

## Guides

${GUIDES.map((g) => `- [${g.title}](${absUrl(`/guides/${g.slug}`)}): ${g.description}`).join("\n")}

## Comparisons

- [${HUB.title}](${absUrl("/compare")}): ${HUB.description}
${COMPARISONS.map((c) => `- [${c.title}](${absUrl(`/compare/${c.slug}`)}): ${c.description}`).join("\n")}

${agentInstructions(install)}

## Optional

- [Privacy Policy](${absUrl("/privacy")})
- [Terms of Service](${absUrl("/terms")})
- [Cookie Policy](${absUrl("/cookies")})
- [Open-source notices](${absUrl("/open-source")})
`;
}

function providerSection(p: ProviderDoc, install: string): string {
  const what = trackedThings(p);
  return `### ${p.name} (\`${p.id}\`)

URL: ${absUrl(`/providers/${p.id}`)}
Group: ${p.group} · Access: ${p.kind}${p.status ? ` · Status: ${p.status}` : ""}
Tracks: ${what.length ? what.join(", ") : "usage"}

${plainText(providerIntro(p))}
${p.setup ? `\nSetup: ${p.setup}\n` : ""}${p.source ? `\nData source: ${p.source}\n` : ""}
${providerFaq(p, install)
  .slice(0, 1)
  .map(([q, a]) => `Q: ${q}\nA: ${a}`)
  .join("\n\n")}
`;
}

export async function buildLlmsFullTxt(): Promise<string> {
  const { providers } = await getProviderDocs();
  const install = installCommandFor();
  const faq = homeFaq(providers.length, install);
  const groups = new Map<string, ProviderDoc[]>();
  for (const p of providers) groups.set(p.group, [...(groups.get(p.group) ?? []), p]);

  return `# Tally — full documentation

> ${SITE.description}

Website: ${absUrl("/")}
This file: ${absUrl("/llms-full.txt")} (index: ${absUrl("/llms.txt")})

## What Tally tracks

${TRACKS.map(([t, d]) => `- **${t}**: ${d}`).join("\n")}

Also: spend and plan-limit alerts by email and web push, CSV export, breakdowns by provider, account, model, project and machine, and periods from today to all time.

## Install

\`\`\`sh
${install}
tally login
\`\`\`

The installer detects OS and CPU, downloads a single static binary to ~/.local/bin (or /usr/local/bin if writable) — no root, no runtime — and sets up the background service: launchd on macOS, a systemd unit on Linux, or an @reboot cron entry where systemd is unavailable. \`tally login\` uses a device code: approve it at ${absUrl("/device")} and the machine appears under Machines. Config lives in ~/.config/tally/config.json (mode 0600), state and logs in ~/.local/state/tally/. XDG_CONFIG_HOME, XDG_STATE_HOME, TALLY_SERVER and TALLY_TOKEN are respected. The agent updates itself daily from releases signed with the maintainer's offline key.

${agentInstructions(install)}

## CLI reference

| Command | What it does |
|---|---|
${COMMANDS.map(([c, d]) => `| \`${c.replace(/\|/g, "\\|")}\` | ${d.replace(/\|/g, "\\|")} |`).join("\n")}

## How cost is computed

- **API-equivalent value** = ${COST_FORMULAS.apiValue}. What your usage would cost at public API prices; input, output, cache reads and cache writes are priced separately from a versioned pricing table (${absUrl("/api/pricing")}).
- **Real spend** = ${COST_FORMULAS.realSpend}. Subscriptions are prorated per day. API-billed accounts use actual billed dollars where the provider reports them, otherwise the API-equivalent estimate. Free accounts count as $0.
- **Value multiplier** = ${COST_FORMULAS.multiplier}. A plan at 12× means you used twelve times its price in API terms.

## Plan limits

Where providers expose them, the agent reports quota windows — Claude's 5-hour session and weekly windows, Codex primary/secondary limits, Cursor's monthly usage, API credit balances — as a percent used plus the reset time. The dashboard counts down to each reset, keeps 30 days of history and can alert at any threshold.

## Privacy

Uploaded: ${UPLOADED.join("; ")}.

Never uploaded: ${NEVER_UPLOADED.join("; ")}.

API keys stay in the agent's local config. Device tokens are stored server-side only as SHA-256 hashes. \`tally sync --dry-run\` prints the exact payload. Deleting the account removes everything from the live database immediately. Full policy: ${absUrl("/privacy")}.

## FAQ

${faq.map(([q, a]) => `### ${q}\n\n${a}`).join("\n\n")}

## Supported tools (${providers.length})

${[...groups.entries()]
  .map(([group, list]) => `## ${group} (${list.length})\n\n${list.map((p) => providerSection(p, install)).join("\n")}`)
  .join("\n")}

## Comparisons

${absLinks(HUB.intro)}

${COMPARISONS.map(
  (c) => `### ${c.title}

URL: ${absUrl(`/compare/${c.slug}`)} · ${c.name}: ${c.url} · Last checked ${c.checked}

${absLinks(c.summary)}

| | Tally | ${c.name} |
|---|---|---|
${c.facts.map((f) => `| ${f.label} | ${(f.tally || "—").replace(/\|/g, "\\|")} | ${(f.them || "—").replace(/\|/g, "\\|")} |`).join("\n")}

Choose ${c.name} if: ${c.chooseThemIf.map(absLinks).join(" ")}
Choose Tally if: ${c.chooseTallyIf.map(absLinks).join(" ")}

Sources: ${c.sources.join(", ")}
`,
).join("\n")}

## Guides

${GUIDES.map(
  (g) => `### ${g.title}

URL: ${absUrl(`/guides/${g.slug}`)} · Updated ${g.updated}

${absLinks(g.summary)}

${g.sections
  .map(
    (s) =>
      `#### ${s.heading}\n\n${s.paragraphs.map(absLinks).join("\n\n")}${s.bullets?.length ? `\n\n${s.bullets.map((b) => `- ${absLinks(b)}`).join("\n")}` : ""}${s.code ? `\n\n\`\`\`sh\n${s.code}\n\`\`\`` : ""}`,
  )
  .join("\n\n")}
${g.faq.length ? `\n${g.faq.map(([q, a]) => `Q: ${q}\nA: ${absLinks(a)}`).join("\n\n")}\n` : ""}`,
).join("\n")}
`;
}

export function textResponse(body: string): Response {
  return new Response(body, {
    headers: {
      "Content-Type": "text/plain; charset=utf-8",
      "Cache-Control": "public, max-age=3600, s-maxage=86400, stale-while-revalidate=604800",
      "X-Robots-Tag": "noindex, follow",
    },
  });
}
