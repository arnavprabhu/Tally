// Product copy shared by the home page, /docs, /providers and the machine-readable
// /llms.txt + /llms-full.txt, so humans and AI crawlers read the same facts.
// Every claim here must match the code (agent CLI usage text, docs, legal terms).

export const TRACKS: [string, string][] = [
  ["Tokens", "Input, output, cache read/write, reasoning — per hour, per model, per project."],
  ["API-equivalent value", "What your usage would cost at public list prices, from a versioned pricing table."],
  ["Real spend", "Subscriptions prorated per day plus actually-billed API dollars. The number your card sees."],
  ["Plan limits", "Claude 5-hour & weekly windows, Codex, Cursor, SuperGrok and more — live %, reset countdowns."],
  ["Every machine", "One agent per laptop, server or VM. Buckets merge without double counting."],
  ["Every account", "Personal, work, API keys. Rename or hide any account label."],
];

export const COMMANDS: [string, string][] = [
  ["tally login [--server URL]", "Link this machine: opens the browser, shows a code, saves a device token."],
  ["tally logout", "Forget the device token on this machine."],
  ["tally status", "Server, device, last sync and detected providers."],
  ["tally sync [--dry-run] [--provider id]", "Collect and upload once. --dry-run prints the exact JSON payload instead."],
  ["tally daemon", "Sync in a loop (default hourly, a couple of minutes past the hour, exponential backoff)."],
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

export const UPLOADED = [
  "Provider & model name",
  "Token & request counts",
  "Cost in USD",
  "Project folder basename",
  "Hostname, OS, arch",
  "Hour bucket timestamps",
  "Plan-limit % and reset time",
  "Account label, e.g. an email (renamable, hideable)",
];

export const NEVER_UPLOADED = [
  "Prompts or completions",
  "Source code or diffs",
  "Full file paths",
  "API keys",
  "OAuth tokens",
  "Browser cookies",
];

export const COST_FORMULAS = {
  apiValue: "Σ tokens × list price (per model)",
  realSpend: "plan $ × 12 ÷ 365 per day + billed API $",
  multiplier: "API-equivalent value ÷ real spend",
};

/** Featured tools for the home page "works with" strip, in order. */
export const FEATURED_PROVIDERS = [
  "claude",
  "codex",
  "cursor",
  "gemini",
  "copilot",
  "hermes",
  "opencode",
  "grok",
  "windsurf",
  "openrouter",
  "openai",
  "claudeplatform",
];

/** Home-page FAQ. Plain-text answers: they are also emitted as FAQPage JSON-LD and in llms-full.txt. */
export function homeFaq(providerCount: number, install: string): [string, string][] {
  return [
    [
      "What is Tally?",
      `Tally is a free AI usage and cost tracker. A small agent runs on each of your machines (macOS and Linux), reads the usage logs and quota APIs your AI tools already have, and syncs only hourly totals to one dashboard: tokens, API-equivalent value, real spend and live plan limits across ${providerCount} supported tools.`,
    ],
    [
      "How do I track Claude Code usage and cost?",
      `Install the agent with \`${install}\`, then run \`tally login\` and approve the machine in your browser. Tally reads Claude Code's session logs under ~/.claude/projects and shows tokens per model, project and machine, what that usage would cost at Anthropic API list prices, and your Claude 5-hour and weekly limit windows with reset countdowns.`,
    ],
    [
      "How do I see my Claude 5-hour and weekly limits?",
      "Tally reports Claude's 5-hour session window and weekly windows as a percent used plus the reset time. The dashboard counts down to each reset, keeps 30 days of history and can alert you by email or web push at any threshold. On macOS, run `tally providers set claude keychain=1` once so the agent can read the login token; on Linux it is read automatically.",
    ],
    [
      "Which AI tools does Tally support?",
      `${providerCount} providers and harnesses, detected automatically: coding agents and harnesses (Claude Code, Codex, Gemini CLI, GitHub Copilot CLI, Grok CLI, Hermes Agent, OpenCode, Kilo, Factory Droid, Pi, UraionCode), IDEs and subscriptions (Cursor, Windsurf, Copilot, Kiro, Augment, Antigravity, ClinePass, OpenCode Go), and billing APIs (OpenAI, Anthropic, OpenRouter, AWS Bedrock, Azure OpenAI, Vertex AI, DeepSeek, xAI and dozens of gateways).`,
    ],
    [
      "Does Tally upload my prompts or code?",
      "No. Prompts, completions, source code, full file paths, API keys, OAuth tokens and cookies never leave your machine. The agent uploads hourly totals (token and request counts, cost in USD, model name) plus a few labels: hostname, project folder name and account label. Run `tally sync --dry-run` to see the exact payload.",
    ],
    [
      "How is API-equivalent value different from real spend?",
      `API-equivalent value is what your usage would cost at public API list prices (${COST_FORMULAS.apiValue}). Real spend is what you actually pay: subscriptions prorated per day plus billed API dollars (${COST_FORMULAS.realSpend}). The value multiplier is ${COST_FORMULAS.multiplier}; a subscription at 12× means you used twelve times its price in API terms.`,
    ],
    [
      "Can I track several machines and accounts?",
      "Yes. Install one agent per laptop, server or VM. Usage merges into one dashboard without double counting, with breakdowns by provider, account, model, project and machine. Personal, work and API accounts can be renamed or hidden.",
    ],
    [
      "Is Tally free?",
      "Yes. Tally is free. Open the dashboard directly; there is no sign-in.",
    ],
    [
      "Which operating systems are supported?",
      "macOS and Linux, on Intel/AMD (amd64) and ARM (arm64). The agent is a single static binary installed to ~/.local/bin without root, and runs as a launchd service on macOS or a systemd unit on Linux (cron @reboot where systemd is unavailable).",
    ],
  ];
}
