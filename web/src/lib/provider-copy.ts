import type { ProviderDoc } from "@/lib/data/provider-docs";

// Public copy for /providers/[id]. Hand-written intros for the most-searched tools
// (every fact is from agent/docs/providers/*.md); everything else is generated from
// the provider's documented capabilities.

const INTROS: Record<string, string> = {
  claude:
    "Tally reads Claude Code's local session logs and shows every token by model, project and machine, what that usage would cost at Anthropic API list prices, and your Claude 5-hour session and weekly limit windows with live reset countdowns. Usage tracking needs no setup.",
  codex:
    "Tally reads Codex rollout logs under ~/.codex and shows tokens by model, project and machine, their API-equivalent cost, and your ChatGPT/Codex primary and secondary rate-limit windows with reset times. It is on by default as soon as ~/.codex exists.",
  cursor:
    "Tally uses your existing Cursor sign-in (read-only) to show your monthly included-usage percent, on-demand spend and per-model token usage events, priced per hour, next to every other AI tool you use.",
  gemini:
    "Tally reads Gemini CLI chat logs under ~/.gemini for per-message token counts, and with your Google login reports the daily Pro, Flash and Flash-Lite quotas as a percent used with reset times.",
  copilot:
    "Tally reads GitHub Copilot CLI usage events for token counts and reports your Copilot premium-request and chat quotas (percent used, requests used of your entitlement, reset date) from the token your Copilot editor plugin or gh already has.",
  hermes:
    "Tally reads every Hermes Agent home and profile's session store (read-only, numbers only) and shows API calls, tokens and the estimated or actual cost Hermes recorded per model and billing route — main loop, subagents, cron and gateway runs included.",
  opencode:
    "OpenCode is the harness/CLI. Tally reads its local database for per-step token usage and cost by model and project. OpenCode Go is the separate provider subscription and is tracked under OpenCode Go.",
  uraioncode:
    "Tally reads UraionCode's local usage ledger (read-only, numbers only) for the CLI, `uraioncode serve` and the desktop app, and shows tokens and cost per model, project and billing route: ChatGPT subscription, Claude subscription, local models and pay-per-token APIs. Turns UraionCode hands to your own Claude Code are counted once, under Claude Code.",
  opencodego:
    "OpenCode Go is the provider subscription, not the OpenCode harness. Tally reads its usage from the OpenCode database and reports your Go session (5-hour), weekly and monthly limits using the credential the OpenCode CLI already stores.",
  windsurf:
    "Tally reports your Windsurf daily and weekly quota usage and plan from the cache Windsurf keeps locally, or live from your Windsurf account with a pasted session bundle.",
  openrouter:
    "With your OpenRouter key (stored only on your machine), Tally shows credits used and remaining, your key's spend cap and reset, and per-model daily tokens, requests and spend for the last 30 days.",
  openai:
    "With an OpenAI Admin key (stored only on your machine), Tally shows your billed OpenAI API costs by line item and daily token usage by model, with API-equivalent cost.",
  claudeplatform:
    "With an Anthropic Admin API key (stored only on your machine), Tally shows your Claude Platform usage and cost reports by model, at daily granularity.",
  grok:
    "Tally reports your SuperGrok / Grok Build credit usage, billing period and prepaid balance, and reads Grok CLI session logs for per-model token usage and cost.",
  kiro: "Tally uses your kiro-cli login (read-only) to report monthly Kiro credits used and any overage.",
  amp: "Tally reports Amp Free daily usage, monthly agent spend and credit balances using the Amp CLI's sign-in or an access token you add once.",
  deepseek:
    "Tally shows your DeepSeek balance and, with a Platform token, per-model daily cache-hit, cache-miss and output tokens, requests and cost for the last 30 days.",
  kilo: "Tally reads the local Kilo database for token usage and cost by model and project, and reports Kilo credits and Kilo Pass usage from your Kilo login.",
  factory:
    "Tally reads Factory Droid session settings for per-session token totals and, with a Factory API key, reports your session, weekly and monthly token limits.",
  bedrock:
    "Tally reads AWS Cost Explorer for your billed Bedrock spend and CloudWatch for hourly input, output and cache tokens and invocations per model.",
  vertexai:
    "Tally reads Cloud Monitoring metrics for hourly Vertex AI token counts and invocations per model, priced at list rates.",
  azureopenai: "Tally reads Azure Cost Management for your billed Azure OpenAI / Foundry costs, daily.",
};

/** Ensures text ends with sentence punctuation before more text follows. */
function sentence(s: string): string {
  const t = s.trim();
  return /[.!?)]$/.test(t) ? t : `${t}.`;
}

/** What Tally reports, as short phrases. */
export function trackedThings(p: ProviderDoc): string[] {
  const t: string[] = [];
  if (p.tracks.tokens) t.push("token usage", "API-equivalent cost");
  if (p.tracks.spend) t.push(p.tracks.tokens ? "billed spend" : "spend");
  if (p.tracks.limits) t.push("plan limits");
  if (p.tracks.credits) t.push("credits & balance");
  return [...new Set(t)];
}

function joinAnd(parts: string[]): string {
  if (parts.length <= 1) return parts[0] ?? "";
  return `${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}`;
}

/** <title> / H1, e.g. "Track Claude Code usage, cost & limits". */
export function providerTitle(p: ProviderDoc): string {
  const parts: string[] = [];
  if (p.tracks.tokens) parts.push("usage");
  if (p.tracks.tokens || p.tracks.spend) parts.push("cost");
  if (p.tracks.limits) parts.push("limits");
  if (p.tracks.credits && parts.length < 3) parts.push("credits");
  if (!parts.length) parts.push("usage");
  const list = parts.length > 1 ? `${parts.slice(0, -1).join(", ")} & ${parts[parts.length - 1]}` : parts[0];
  return `Track ${p.name} ${list}`;
}

function howSentence(p: ProviderDoc): string {
  const k = p.kind;
  if (k.includes("Local logs")) return `It reads the usage ${p.name} already records on your machine, read-only, so token tracking needs no API key.`;
  if (k.includes("Local login")) return `It uses your existing ${p.name} sign-in, read-only — tokens are never refreshed or written.`;
  if (k.includes("API key")) return `Add a credential once with \`tally keys set ${p.id}\`; it stays in the agent's local config and is never uploaded.`;
  return "";
}

export function providerIntro(p: ProviderDoc): string {
  if (INTROS[p.id]) return INTROS[p.id];
  const what = trackedThings(p);
  return `Tally tracks your ${p.name} ${joinAnd(what.length ? what : ["usage"])} on every machine, next to all your other AI tools, in one free dashboard. ${howSentence(p)}`.trim();
}

/** ≤ ~160 char meta description. */
export function providerDescription(p: ProviderDoc): string {
  const what = trackedThings(p);
  const base = `Free ${p.name} tracker: ${joinAnd(what.length ? what : ["usage"])} across every machine and account, in one dashboard with alerts.`;
  const full = `${base} Prompts never leave your machine.`;
  return full.length <= 160 ? full : base;
}

export function providerFaq(p: ProviderDoc, install: string): [string, string][] {
  const faq: [string, string][] = [
    [
      `How do I track ${p.name} usage with Tally?`,
      `Install the agent with \`${install}\`, run \`tally login\` and approve the machine in your browser. ${
        p.setup ? `${p.name} setup: ${sentence(p.setup)}` : `Tally detects ${p.name} automatically.`
      } Run \`tally providers\` to confirm it is detected and enabled.`,
    ],
    [
      `Does Tally see my ${p.name} prompts, code or keys?`,
      "No. Only hourly totals leave your machine: token and request counts, cost in USD, model name, plan-limit percentages, plus hostname, project folder name and account label. Prompts, completions, source code, file paths, API keys, OAuth tokens and cookies never do. `tally sync --dry-run` prints the exact payload.",
    ],
  ];
  if (p.tracks.limits) {
    faq.push([
      `Can Tally alert me before I hit my ${p.name} limit?`,
      `Yes. Tally reports ${p.name}'s quota windows as a percent used plus the reset time, counts down to each reset on the dashboard, keeps 30 days of history, and can email you or send a web push notification at any threshold you set.`,
    ]);
  }
  if (p.tracks.tokens) {
    faq.push([
      `How does Tally calculate ${p.name} cost?`,
      `API-equivalent value multiplies each token type (input, output, cache read, cache write) by the model's public list price from a versioned pricing table. Where ${p.name} records its own cost, Tally uses that. Real spend adds your subscription price prorated per day plus billed API dollars, so you can see your value multiplier.`,
    ]);
  }
  faq.push([
    "Is Tally free?",
    "Yes. Tally is currently provided free of charge and runs on macOS and Linux.",
  ]);
  return faq;
}
