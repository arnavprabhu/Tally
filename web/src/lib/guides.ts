// Long-form guides under /guides. Every fact here comes from the repo (README.md, SPEC.md,
// agent/docs/providers/*.md, /docs). Paragraphs are plain text so they can also be emitted
// to /llms-full.txt. The only markup allowed is an inline internal link: [text](/path).

export type GuideSection = { id: string; heading: string; paragraphs: string[]; bullets?: string[]; code?: string };

export type Guide = {
  slug: string;
  title: string;
  description: string;
  keywords: string[];
  /** YYYY-MM-DD */
  updated: string;
  /** The answer-first paragraph, plain text. */
  summary: string;
  sections: GuideSection[];
  faq: [string, string][];
  /** Provider ids, each with a page at /providers/<id>. */
  related: string[];
};

const UPDATED = "2026-10-27";
const INSTALL = "curl -fsSL https://tally.example.com/install.sh | sh\ntally login";

/** Shared "what leaves the machine" section, so every guide states the same rule. */
function privacySection(extra?: string): GuideSection {
  return {
    id: "privacy",
    heading: "What leaves your machine",
    paragraphs: [
      "Only numbers and a few labels are uploaded: token and request counts, cost in USD, model name, the hour bucket, the project folder name (the basename only, never the full path), the hostname, plan-limit percentages with reset times, and an account label such as an email, which you can rename or hide. Account ids are hashed before upload.",
      "Prompts, completions, source code, file paths, API keys, OAuth tokens and cookies never leave the machine. Keys you add with tally keys set are stored locally in ~/.config/tally/config.json with mode 0600. Run tally sync --dry-run to print the exact JSON payload before anything is sent. The full policy is on the [privacy page](/privacy).",
      ...(extra ? [extra] : []),
    ],
  };
}

export const GUIDES: Guide[] = [
  /* ───────────────────────── 1. Claude Code usage and cost ───────────────────────── */
  {
    slug: "track-claude-code-usage",
    title: "How to Track Claude Code Token Usage and Cost",
    description:
      "Track Claude Code tokens and cost per model, project and machine. Tally reads Claude Code's local logs, prices them at API rates and merges every machine.",
    keywords: [
      "Claude Code usage",
      "Claude Code token usage",
      "Claude Code cost",
      "track Claude Code tokens",
      "Claude Code usage across machines",
      "Claude Code cost per project",
      "Claude Code API cost",
    ],
    updated: UPDATED,
    summary:
      "To track Claude Code token usage and cost, install the Tally agent on each machine with curl -fsSL https://tally.example.com/install.sh | sh and run tally login. The agent reads the JSONL transcripts Claude Code already writes under ~/.claude/projects, prices every token at public API list prices, and uploads hourly totals to one dashboard, broken down by model, project and machine. Prompts and code never leave your computer.",
    sections: [
      {
        id: "how-it-works",
        heading: "Where Claude Code usage comes from",
        paragraphs: [
          "Claude Code records every response it gets, including token counts, in JSONL transcripts on disk. Tally's claude provider reads those files from ~/.claude/projects, ~/.config/claude/projects and $CLAUDE_CONFIG_DIR, and also picks up Claude Desktop agent and code sessions and claude-swap profiles. The account label comes from ~/.claude.json. No API key and no setup are needed for usage: if Claude Code is installed, the agent detects it.",
          "Each record is split into input, output, cache read, cache write and reasoning tokens, then bucketed by hour, model and project. The project is the basename of the working folder, so a session in ~/code/acme-api shows up as acme-api. Details for this provider are on the [Claude Code provider page](/providers/claude).",
        ],
      },
      {
        id: "setup",
        heading: "Set it up in two commands",
        paragraphs: [
          "The installer downloads a single static binary for macOS or Linux into ~/.local/bin, with no root and no runtime. It also installs a background service: a launchd LaunchAgent on macOS, a systemd user unit on Linux, or an @reboot cron entry where systemd is not available. tally login opens your browser with a device code. Approve it and syncing starts within seconds.",
        ],
        code: `${INSTALL}\ntally status            # account, service, last sync, detected providers\ntally sync --dry-run    # print the exact payload without uploading`,
      },
      {
        id: "cost",
        heading: "How the cost is calculated",
        paragraphs: [
          "Tally reports two dollar figures. API-equivalent value is the sum of tokens times the public list price for each model, with input, output, cache reads and cache writes priced separately from a versioned pricing table. That is what your Claude Code usage would have cost on the API.",
          "Real spend is what you actually pay: a subscription is prorated per day as plan price × 12 ÷ 365, and API-billed accounts use the dollars you were billed. Tally detects the Claude plan from your login where it can, and you can set or correct the monthly price on the Accounts page. Your edits are never overwritten. Both formulas are documented under [how cost is computed](/docs#cost), and the ratio between them is explained in [is your AI subscription worth it](/guides/is-your-ai-subscription-worth-it).",
        ],
      },
      {
        id: "machines",
        heading: "Combine usage from several machines",
        paragraphs: [
          "Run the same two commands on every laptop, desktop, server or VM where you use Claude Code. Each machine uploads absolute totals per machine, provider, account, model, project and hour, so retries and several machines never double count. The daemon syncs every five minutes and updates itself once a day from a signed release.",
          "The dashboard can show today, 7 days, 30 days, this month, all time or a custom range, with breakdowns by provider, account, model, project and machine. You can export a CSV of everything you have uploaded.",
        ],
        bullets: [
          "Tokens per model: see which models drive most of your usage.",
          "Cost per project: compare repositories by API-equivalent value.",
          "Cost per machine: find the box running long agent sessions.",
          "Alerts: set a daily, weekly or monthly spend threshold by email or web push.",
        ],
      },
      {
        id: "limits",
        heading: "Add plan limits too",
        paragraphs: [
          "Usage needs no setup, but Claude's 5-hour and weekly limit windows come from your Claude Code login. On Linux the agent reads ~/.claude/.credentials.json automatically. On macOS the token lives in the Keychain, so run tally providers set claude keychain=1 once and choose Always Allow, or run tally sync interactively. The full walkthrough is in [check Claude Code usage limits](/guides/claude-code-usage-limits).",
        ],
      },
      privacySection(),
    ],
    faq: [
      [
        "Does Tally need an Anthropic API key to track Claude Code?",
        "No. Claude Code usage comes from the JSONL transcripts it already writes on disk, so no key is needed. An Anthropic Admin API key is only used if you also want billed Claude Platform (API) costs, via tally keys set claudeplatform.",
      ],
      [
        "Is the Claude Code cost Tally shows what I actually pay?",
        "Tally shows two numbers. API-equivalent value is your tokens priced at public list prices. Real spend is your subscription prorated per day (plan price × 12 ÷ 365) plus any API dollars you were billed. On a subscription, real spend is usually the number your card sees.",
      ],
      [
        "Will usage from two machines be counted twice?",
        "No. Each machine uploads absolute hourly totals keyed by machine, provider, account, model, project and hour, so every bucket is written once and retries overwrite the same row.",
      ],
      [
        "Does Tally upload my prompts or code?",
        "No. Only token counts, request counts, cost, model, hour, project folder name, hostname and plan-limit percentages are uploaded. You can check the exact payload with tally sync --dry-run.",
      ],
    ],
    related: ["claude", "claudeplatform", "codex"],
  },

  /* ───────────────────────── 2. Claude Code limits ───────────────────────── */
  {
    slug: "claude-code-usage-limits",
    title: "Check Claude Code 5-Hour and Weekly Limits",
    description:
      "See how much of your Claude Code 5-hour session and weekly limits you have used, with live reset countdowns and alerts, across every machine you work on.",
    keywords: [
      "Claude Code usage limits",
      "Claude 5-hour limit",
      "Claude weekly limit",
      "Claude Code limit reset",
      "Claude Code session limit",
      "Claude Max limits",
      "Claude Opus weekly limit",
    ],
    updated: UPDATED,
    summary:
      "To check your Claude Code 5-hour session and weekly limits, install Tally, run tally login, and give the agent access to your Claude Code login. It reads the same usage windows Claude reports for your account and shows each one on the dashboard as a percent used with a live countdown to its reset. You can also get an email or push alert when a window crosses a threshold such as 80%.",
    sections: [
      {
        id: "windows",
        heading: "Which Claude limit windows Tally shows",
        paragraphs: [
          "Claude subscriptions meter usage in rolling windows. Tally's claude provider asks Anthropic's usage endpoint with your existing Claude Code OAuth login and reports every window it returns. Each window carries a percent used and a reset time.",
        ],
        bullets: [
          "5-hour session: the short rolling window.",
          "Weekly (all models): the overall seven-day window.",
          "Weekly model-scoped windows, such as Opus or Sonnet only, when your plan has them.",
          "Extra usage (monthly), when it is reported for your account.",
        ],
      },
      {
        id: "setup",
        heading: "Set up limit tracking",
        paragraphs: [
          "Install the agent and link the machine. Usage tracking works right away; limits need read access to the Claude Code credentials. On Linux the agent reads ~/.claude/.credentials.json automatically. On macOS Claude Code keeps its token in the Keychain, and the background service never triggers a Keychain prompt on its own. Opt in once with the command below and click Always Allow on the one-time prompt, or run tally sync in a terminal, which may read it interactively.",
          "The agent only reads the token. It never refreshes or writes it, so it cannot interfere with Claude Code. If the token has expired, limits are skipped until Claude Code refreshes it the next time you use it.",
        ],
        code: `${INSTALL}\n# macOS only: allow the background service to read Claude Code's Keychain item\ntally providers set claude keychain=1\ntally sync              # one sync now; the service repeats every 5 minutes`,
      },
      {
        id: "countdowns",
        heading: "Read the reset countdowns",
        paragraphs: [
          "Each window appears on the dashboard as a meter with the percent used and a countdown to the reset, for example a weekly window at 38% that resets in 3 days 4 hours. The Limits page lists every window across all your providers and accounts with a short history, and the dashboard keeps 30 days of limit history. If you use more than one Claude account, each one has its own windows.",
          "Because the agent syncs every five minutes, the meter stays close to what Claude reports. Limits are a snapshot of the latest state, so running the agent on several machines with the same account still shows one set of windows for that account. More on windows in the [plan limits docs](/docs#limits).",
        ],
      },
      {
        id: "alerts",
        heading: "Get warned before you hit a limit",
        paragraphs: [
          "On the Alerts page, create a limit rule for a provider or account and a window, such as the Claude weekly window. Thresholds default to 50%, 80% and 100%, and each one fires once per reset period by email, web push or both. Alerts are evaluated every time a machine syncs, so they arrive in close to real time.",
        ],
      },
      {
        id: "usage",
        heading: "See what used the limit",
        paragraphs: [
          "A limit percentage tells you how close you are, not why. The same agent also reads Claude Code's local transcripts, so you can see tokens and API-equivalent value per model, project and machine for the same period. That makes it easy to spot the session or repository that burned through a window. See [how to track Claude Code token usage and cost](/guides/track-claude-code-usage).",
        ],
      },
      privacySection(
        "For limits, only the window name, label, percent used and reset time are uploaded. The OAuth token used to read them stays on the machine.",
      ),
    ],
    faq: [
      [
        "How do I see when my Claude 5-hour limit resets?",
        "Tally shows a countdown to the reset of every Claude window, including the 5-hour session and the weekly windows, next to the percent used. The reset time comes from Claude's own usage data for your account.",
      ],
      [
        "Why does Tally show usage but no limits on my Mac?",
        "On macOS Claude Code stores its login token in the Keychain, and the background service does not read the Keychain unless you opt in. Run tally providers set claude keychain=1 and choose Always Allow, or run tally sync in a terminal.",
      ],
      [
        "Does Tally track the weekly Opus limit?",
        "Yes, when Claude reports it for your plan. Model-scoped weekly windows such as Opus or Sonnet only appear as separate windows next to the all-models weekly window.",
      ],
      [
        "Can Tally alert me before I hit my Claude limit?",
        "Yes. Create a limit alert for the window you care about. The default thresholds are 50%, 80% and 100%, and alerts go out by email or web push.",
      ],
    ],
    related: ["claude", "codex", "cursor"],
  },

  /* ───────────────────────── 3. Is your subscription worth it ───────────────────────── */
  {
    slug: "is-your-ai-subscription-worth-it",
    title: "Is Your AI Subscription Worth It? Measure It",
    description:
      "Compare the API-equivalent value of your AI usage with what you really pay. Tally's value multiplier shows if a Claude, ChatGPT or Cursor plan pays off.",
    keywords: [
      "Claude Max worth it",
      "is Claude Pro worth it",
      "ChatGPT Pro worth it",
      "Cursor subscription worth it",
      "AI subscription value",
      "API-equivalent cost",
      "subscription vs API cost",
      "value multiplier",
    ],
    updated: UPDATED,
    summary:
      "An AI subscription is worth it when the API-equivalent value of your usage is higher than what you actually pay for the plan. Tally measures both: it prices every token you use at public API list prices, prorates your subscription per day, and divides one by the other. That ratio, the value multiplier, tells you how many times over a plan has paid for itself.",
    sections: [
      {
        id: "two-numbers",
        heading: "Two numbers: API value and real spend",
        paragraphs: [
          "API-equivalent value is what your usage would cost if you paid per token: Σ tokens × list price for each model. Input, output, cache reads and cache writes are priced separately from a versioned, public pricing table, so the number is comparable across tools and over time.",
          "Real spend is what leaves your bank account. Each subscription is prorated per day as plan price × 12 ÷ 365. Accounts billed per token use the dollars the provider actually billed, where it reports them, and the API-equivalent estimate otherwise. Free accounts count as $0. The formulas are documented under [how cost is computed](/docs#cost).",
        ],
      },
      {
        id: "multiplier",
        heading: "The value multiplier",
        paragraphs: [
          "Value multiplier = API-equivalent value ÷ real spend. A Max plan at 12× means you used twelve times its price in API terms. At 1× the plan costs exactly what the same usage would cost on the API. Below 1× you would have paid less per token.",
          "The dashboard shows the multiplier for any period: today, 7 days, 30 days, this month, all time or a custom range. Because both sides are prorated per day, short periods are comparable with long ones.",
        ],
        bullets: [
          "Well above 1×: the subscription is doing its job.",
          "Around 1×: the plan and paying per token cost about the same for you.",
          "Below 1×: a smaller plan, or paying per token, may cost less.",
        ],
      },
      {
        id: "measure",
        heading: "How to measure it for your plans",
        paragraphs: [
          "Install the agent on every machine where you use AI tools, then check the Accounts page. Tally detects the plan where the provider reports it, for example Claude Max tiers from your Claude Code login, ChatGPT plan types from your Codex login, and Cursor membership types. When a public price is known it is filled in; otherwise set the monthly price yourself. Each account also has a billing mode: subscription, api or free.",
          "Your edits to labels, prices and billing modes are never overwritten by the agent. Add API keys for pay-per-token accounts with tally keys set <provider> so their billed dollars count toward real spend.",
        ],
        code: `${INSTALL}\ntally providers          # what was detected on this machine\ntally keys set openrouter  # optional: billed API dollars, key stays local`,
      },
      {
        id: "compare",
        heading: "Compare subscriptions across tools",
        paragraphs: [
          "Tally splits value and spend by provider and account, so you can see each subscription on its own: a Claude plan through [Claude Code](/providers/claude), a ChatGPT plan through [Codex](/providers/codex), and a [Cursor](/providers/cursor) plan, side by side. If one plan sits near 1× while another is far above it, that is a concrete reason to change tiers.",
          "Limit windows help explain the result. A high multiplier together with a weekly window that keeps hitting 100% means the plan is fully used. A low multiplier with mostly empty windows means you are paying for headroom you do not use. See [check Claude Code usage limits](/guides/claude-code-usage-limits).",
        ],
      },
      {
        id: "caveats",
        heading: "What the multiplier does not tell you",
        paragraphs: [
          "API-equivalent value assumes you would have used exactly the same tokens on the API, at list price. It does not include discounts you might negotiate, and it ignores what a plan gives you beyond tokens. Treat it as a consistent yardstick for comparing plans and periods, not as an invoice.",
        ],
      },
      privacySection(),
    ],
    faq: [
      [
        "What is API-equivalent value?",
        "It is what your AI usage would cost at public API list prices: the sum of tokens times the per-model price, with input, output, cache reads and cache writes priced separately.",
      ],
      [
        "How does Tally compute real spend for a subscription?",
        "It prorates the plan price per day as plan price × 12 ÷ 365, then adds any API dollars you were actually billed. Free accounts count as $0.",
      ],
      [
        "What does a value multiplier of 12× mean?",
        "It means the usage in that period would have cost twelve times what you paid for the plan, if you had paid per token at list prices.",
      ],
      [
        "Where do plan prices come from?",
        "Tally fills in the price when the plan and its public price are known, and you can set or correct it on the Accounts page. Your edits are never overwritten.",
      ],
    ],
    related: ["claude", "codex", "cursor", "openrouter"],
  },

  /* ───────────────────────── 4. Codex usage and limits ───────────────────────── */
  {
    slug: "track-codex-usage-limits",
    title: "Track OpenAI Codex Usage and Rate Limits",
    description:
      "Track OpenAI Codex CLI token usage, API-equivalent cost and primary/secondary rate-limit windows with reset times. Tally reads Codex's local logs and login.",
    keywords: [
      "Codex usage",
      "Codex usage limits",
      "Codex rate limits",
      "Codex CLI token usage",
      "Codex 5-hour limit",
      "Codex weekly limit",
      "OpenAI Codex cost",
    ],
    updated: UPDATED,
    summary:
      "To track OpenAI Codex usage and rate limits, install Tally and run tally login. The agent reads Codex's rollout logs in ~/.codex/sessions for token usage and cost, and reads your Codex login to report the primary and secondary rate-limit windows, usually a 5-hour session and a weekly window, with their reset times. It works with no setup when ~/.codex exists.",
    sections: [
      {
        id: "usage",
        heading: "Where Codex usage comes from",
        paragraphs: [
          "Codex writes a rollout log for every session under ~/.codex/sessions, plus archived sessions in ~/.codex/archived_sessions. Tally's codex provider reads both, or $CODEX_HOME if you set it. It takes the model from each turn and the project from the basename of the working folder, then buckets tokens by hour, model and project.",
          "OpenAI-style counts include cached input inside input tokens and reasoning inside output tokens. Tally splits them out into input, cache read, cache write, output and reasoning, so nothing is counted twice. Forked, resumed and subagent sessions copy their parent's history into the child log, and Tally deduplicates those copies so only new usage counts. Compressed .zst archives are skipped. More on the [Codex provider page](/providers/codex).",
        ],
      },
      {
        id: "limits",
        heading: "Primary and secondary rate-limit windows",
        paragraphs: [
          "Codex reports two rate-limit windows, primary and secondary. Tally reads them from ChatGPT's usage endpoint with the access token in ~/.codex/auth.json. The token is read only and never refreshed. If the call is not possible, it falls back to the newest rate-limit block in your logs.",
          "Windows are named by their length: a 300-minute window becomes the 5-hour session, a 10,080-minute window becomes weekly, and anything else stays primary or secondary. Additional per-model rate limits appear as their own session and weekly windows, and a credit balance appears as credits. A window whose reset time has passed shows 0% until Codex reports a new one.",
        ],
        bullets: [
          "Percent used for each window.",
          "A live countdown to each reset on the dashboard.",
          "Limit alerts at thresholds you pick, by email or web push.",
        ],
      },
      {
        id: "setup",
        heading: "Set it up",
        paragraphs: [
          "There is nothing to configure for Codex. The provider is on by default when ~/.codex exists. Install, log in, and check that codex is listed as detected. If you prefer that the agent never calls the usage endpoint, turn it off and Tally uses the log fallback for limits.",
        ],
        code: `${INSTALL}\ntally providers                        # codex should show as detected\ntally sync --provider codex --dry-run  # inspect the Codex payload\ntally providers set codex usage_api=false  # optional: limits from logs only`,
      },
      {
        id: "plans",
        heading: "Plan, account and cost",
        paragraphs: [
          "The account label is the email in your Codex login, and the plan comes from the ChatGPT plan type in the same file, such as Free, Plus, Pro, Team or Enterprise. If Codex is signed in with an API key instead, the account is treated as API-billed. You can set or correct the plan price on the Accounts page.",
          "Codex tokens are priced at public API list prices to give the API-equivalent value, and your plan is prorated per day for real spend. Their ratio is the value multiplier, explained in [is your AI subscription worth it](/guides/is-your-ai-subscription-worth-it). Formulas are under [how cost is computed](/docs#cost).",
        ],
      },
      {
        id: "machines",
        heading: "Codex on several machines",
        paragraphs: [
          "Install the agent everywhere you run Codex. Every machine uploads absolute hourly totals keyed by machine, so the dashboard adds them without double counting, and limit windows for the same account show once. If you also use other agents, see [one dashboard for all your AI tools](/guides/track-ai-spend-across-tools).",
        ],
      },
      privacySection(),
    ],
    faq: [
      [
        "What are the Codex primary and secondary windows?",
        "They are the two rate-limit windows Codex reports for your account. Tally names them by length: a 300-minute window is the 5-hour session, a 10,080-minute window is weekly, and others keep the names primary and secondary.",
      ],
      [
        "Does Tally need an OpenAI API key for Codex?",
        "No. Codex usage comes from its local rollout logs, and limits come from your existing Codex login in ~/.codex/auth.json. An OpenAI Admin key is only needed for billed OpenAI API costs, via tally keys set openai.",
      ],
      [
        "Does Tally double count forked or resumed Codex sessions?",
        "No. Child sessions copy their parent's token records, and Tally deduplicates those copies so only the child's own usage counts.",
      ],
      [
        "Can I stop Tally from calling the Codex usage endpoint?",
        "Yes. Run tally providers set codex usage_api=false. Tally then reads rate-limit windows from the newest rate-limit block in your Codex logs.",
      ],
    ],
    related: ["codex", "openai", "claude"],
  },

  /* ───────────────────────── 5. Cursor usage ───────────────────────── */
  {
    slug: "track-cursor-usage",
    title: "Track Cursor Usage, Quota and On-Demand Spend",
    description:
      "Track your Cursor monthly included usage, usage-based (on-demand) spend and per-model token usage with reset dates, from your existing Cursor sign-in.",
    keywords: [
      "Cursor usage",
      "Cursor usage tracker",
      "Cursor monthly limit",
      "Cursor request quota",
      "Cursor usage-based pricing",
      "Cursor on-demand spend",
      "Cursor token usage",
    ],
    updated: UPDATED,
    summary:
      "To track Cursor usage, install Tally on a machine where Cursor or cursor-agent is signed in and run tally login. The agent uses that existing session to read your monthly included usage, usage-based (on-demand) spend and reset date, plus per-model usage events with their cost. Everything appears next to your other AI tools on one dashboard, with no API key needed.",
    sections: [
      {
        id: "data",
        heading: "What Tally reads from Cursor",
        paragraphs: [
          "Tally's cursor provider finds your session in the Cursor app's local state database, or in ~/.config/cursor/auth.json for cursor-agent. It opens the database read-only and never refreshes or writes tokens. With that session it asks Cursor for your usage summary and your usage events.",
        ],
        bullets: [
          "Monthly: percent of included usage, plus used and limit in dollars, with the cycle reset.",
          "Separate monthly windows for Auto and API usage when Cursor reports them.",
          "On-demand: usage-based spend in dollars beyond what is included.",
          "Monthly requests, for accounts on the older request-based plans.",
          "Usage events: tokens and cost per model, grouped by hour.",
        ],
      },
      {
        id: "setup",
        heading: "Set it up",
        paragraphs: [
          "If Cursor or cursor-agent is signed in on the machine, there is nothing to configure. Install, log in, and check that cursor is detected. If neither is signed in, for example on a server, paste the Cookie header from cursor.com with tally keys set cursor, or set CURSOR_COOKIE. Tally never reads browser cookies itself, and the pasted value stays on the machine.",
        ],
        code: `${INSTALL}\ntally providers            # cursor should show as detected\ntally keys set cursor      # only if Cursor isn't signed in on this machine\ntally sync --provider cursor --dry-run`,
      },
      {
        id: "quota",
        heading: "Watch the monthly quota and reset",
        paragraphs: [
          "The monthly window appears on the dashboard as a meter with a countdown to the next cycle, next to Claude, Codex and any other limits you have. Create a limit alert on the Alerts page to be told at 50%, 80% or 100% by email or web push, before usage-based charges start. The [plan limits docs](/docs#limits) explain how windows are stored.",
        ],
      },
      {
        id: "spend",
        heading: "Usage-based spend and value",
        paragraphs: [
          "Cursor's usage events carry the cost Cursor reports, so you can see which models drive your bill. On first sync the agent pages back up to 35 days of events. After that it only fetches recent hours and replaces them, so totals stay exact.",
          "Tally detects the Cursor membership type and fills in the price for known plans; you can edit it on the Accounts page. Real spend prorates the plan per day, and the value multiplier compares it with API-equivalent value. See [is your AI subscription worth it](/guides/is-your-ai-subscription-worth-it) and [how cost is computed](/docs#cost).",
        ],
      },
      {
        id: "machines",
        heading: "Cursor on more than one machine",
        paragraphs: [
          "Cursor's usage events describe the whole account, not a single machine. When the same Cursor account is collected on several machines, the server keeps one copy of each hour, so it is never counted twice. If you would rather fetch events from only one machine, run tally providers set cursor events=off on the others; limits still sync. Provider details are on the [Cursor provider page](/providers/cursor).",
        ],
      },
      privacySection(),
    ],
    faq: [
      [
        "Does Tally need a Cursor API key?",
        "No. If the Cursor app or cursor-agent is signed in, Tally uses that session read-only. Otherwise you can paste the cursor.com Cookie header with tally keys set cursor, and it stays on your machine.",
      ],
      [
        "Can Tally show my Cursor usage-based spend?",
        "Yes. The on-demand window shows usage-based spend in dollars, and usage events show cost per model per hour as Cursor reports it.",
      ],
      [
        "Will Cursor usage double count if I sign in on two machines?",
        "No. Cursor's events are account-wide, so the server keeps one copy per hour for each account no matter how many machines report it.",
      ],
      [
        "How far back does Tally import Cursor usage?",
        "On the first sync the agent fetches up to 35 days of usage events. After that it keeps the recent hours up to date.",
      ],
    ],
    related: ["cursor", "claude", "codex", "copilot"],
  },

  /* ───────────────────────── 6. All tools in one dashboard ───────────────────────── */
  {
    slug: "track-ai-spend-across-tools",
    title: "Track AI Spend Across All Your Tools",
    description:
      "One dashboard for tokens, cost and limits across Claude Code, Codex, Cursor, Gemini CLI, Copilot, OpenRouter and 100+ AI tools, on every machine you use.",
    keywords: [
      "AI spend tracker",
      "AI usage dashboard",
      "track AI costs",
      "LLM cost tracking",
      "AI coding tools cost",
      "OpenRouter usage",
      "Gemini CLI usage",
      "GitHub Copilot usage",
    ],
    updated: UPDATED,
    summary:
      "To track AI spend across all your tools, install the Tally agent on each machine and run tally login. It detects 110 providers automatically, including Claude Code, Codex, Cursor, Gemini CLI, GitHub Copilot and OpenRouter, and syncs tokens, API-equivalent value, real spend and live plan limits into one dashboard. Nothing is enabled unless the tool is found on the machine or you give it a key.",
    sections: [
      {
        id: "sources",
        heading: "Three kinds of sources",
        paragraphs: [
          "Tally collects from whatever each tool already exposes, so most tools need no setup at all.",
        ],
        bullets: [
          "Local logs, token-level and no key needed: Claude Code, Codex, Gemini CLI, GitHub Copilot CLI, Grok CLI, Hermes Agent, OpenCode, Kilo, Factory Droid, Pi, Muse Code and JetBrains AI.",
          "Plan and quota APIs, from your existing login: Claude, ChatGPT/Codex, Cursor, SuperGrok, Copilot, Antigravity, Augment, Kiro, ClinePass, Hugging Face and more.",
          "Billing APIs, with a key that stays on the machine: OpenAI, Anthropic (Claude Platform), OpenRouter, AWS Bedrock, Azure OpenAI, Mistral, DeepSeek, Groq, Fireworks, DeepInfra and dozens of gateways and resellers.",
        ],
      },
      {
        id: "setup",
        heading: "Set it up on every machine",
        paragraphs: [
          "Run the installer and tally login on each laptop, server or VM. The background service syncs every five minutes, starts at login or boot, and updates itself once a day from a release signed with the maintainer's offline key. Then list what was found and add keys for any pay-per-token accounts.",
        ],
        code: `${INSTALL}\ntally providers                 # every provider, detected and enabled\ntally keys set openrouter       # add a key; stored locally, mode 0600\ntally providers enable bedrock  # some providers are off by default\ntally status                    # service, last sync, providers`,
      },
      {
        id: "dashboard",
        heading: "What the dashboard shows",
        paragraphs: [
          "Every tool lands in the same views. Totals cover real spend, API-equivalent value, tokens and requests for today, 7 days, 30 days, this month, all time or a custom range. The chart can show API value, real spend or tokens split by provider, and breakdown tables cover provider, account, model, project and machine.",
          "Plan limits from every provider sit together with live reset countdowns: Claude's 5-hour and weekly windows, Codex's primary and secondary windows, Cursor's monthly quota, Gemini CLI's daily quotas, Copilot's premium requests and API credit balances. Spend and limit alerts go out by email and web push, and you can export a CSV of everything you have uploaded.",
        ],
      },
      {
        id: "examples",
        heading: "Notes on popular tools",
        paragraphs: [
          "[Claude Code](/providers/claude) and [Codex](/providers/codex) are read from local logs, with limits from your login; see the guides on [Claude Code usage](/guides/track-claude-code-usage) and [Codex limits](/guides/track-codex-usage-limits). [Cursor](/providers/cursor) uses your signed-in session; see [track Cursor usage](/guides/track-cursor-usage).",
          "[Gemini CLI](/providers/gemini) usage comes from its local chat logs, and with a Google login Tally also reports daily quotas per model family. [GitHub Copilot](/providers/copilot) usage comes from the Copilot CLI session store, and premium and chat request quotas come from your existing GitHub token. [OpenRouter](/providers/openrouter) needs an API key or management key: Tally reads credits used and remaining, the key spend cap, and per-model daily tokens, requests and spend.",
        ],
      },
      {
        id: "accounts",
        heading: "Accounts, machines and double counting",
        paragraphs: [
          "Personal, work and API accounts are kept apart, and you can rename or hide any account label. The same account seen from two machines merges into one account. Usage is uploaded as absolute hourly totals per machine, provider, account, model, project and hour, so retries never double count, and account-wide data from vendor APIs is kept once per account even when several machines report it.",
          "Each account has a billing mode, subscription, api or free, which decides how real spend is computed. The formulas are under [how cost is computed](/docs#cost), and the full provider list is in the [docs](/docs).",
        ],
      },
      privacySection(),
    ],
    faq: [
      [
        "Which AI tools does Tally support?",
        "110 providers, including Claude Code, Codex, Cursor, Gemini CLI, GitHub Copilot, OpenRouter, the OpenAI and Anthropic APIs, AWS Bedrock and many gateways. Run tally providers to see the full list and what was detected on your machine.",
      ],
      [
        "Do I need API keys for every tool?",
        "No. Tools with local logs or an existing login work without keys. Keys are only needed for billing APIs such as OpenRouter or the OpenAI API, and they are stored locally in ~/.config/tally/config.json.",
      ],
      [
        "Does Tally work on Linux servers?",
        "Yes. The agent is a single static binary for macOS and Linux. On Linux it runs as a systemd user unit, a system unit for root, or an @reboot cron entry where systemd is not available.",
      ],
      [
        "Is Tally free?",
        "Yes. Tally is free to use.",
      ],
      [
        "What data does Tally upload?",
        "Only hourly totals and a few labels: token and request counts, cost, model, project folder name, hostname, plan-limit percentages and account labels. Prompts, code, file paths, keys, tokens and cookies never leave the machine.",
      ],
    ],
    related: ["claude", "codex", "cursor", "gemini", "copilot", "openrouter"],
  },
];

const BY_SLUG = new Map(GUIDES.map((g) => [g.slug, g]));

export function getGuide(slug: string): Guide | undefined {
  return BY_SLUG.get(slug);
}
