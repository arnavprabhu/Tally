// Comparison pages under /compare. Every competitor fact here was read from that project's own
// README, site or docs on the `checked` date (URLs in `sources`). If a fact could not be verified
// it is left out rather than guessed. Tally facts come from README.md, lib/content.ts, /docs,
// /privacy and agent/docs/providers. Strings are plain text; the only markup allowed is an inline
// internal link: [text](/path).

export type Competitor = {
  slug: string;
  name: string;
  url: string;
  category: "local CLI tracker" | "desktop/menu-bar app" | "LLM observability" | "LLM gateway/proxy" | string;
  oneLiner: string;
  /** The first seven labels are the same for every competitor (see HUB_COLUMNS); extras follow. */
  facts: { label: string; tally: string; them: string }[];
  chooseThemIf: string[];
  chooseTallyIf: string[];
  /** URLs actually read for this page. */
  sources: string[];
  /** YYYY-MM-DD */
  checked: string;
};

export type Comparison = Competitor & {
  /** <= 60 characters; the layout appends " — Tally". */
  title: string;
  /** 140-160 characters. */
  description: string;
  /** Answer-first paragraph, plain text. */
  summary: string;
  faq: [string, string][];
};

export const CHECKED = "2026-10-27";

/** Columns of the /compare hub table, in order. Each is a fact label shared by every comparison. */
export const HUB_COLUMNS = [
  "Data source",
  "Tools covered",
  "Plan limits",
  "Multiple machines",
  "Where data lives",
  "Open source",
  "Price",
] as const;

type HubLabel = (typeof HUB_COLUMNS)[number];

/** Tally's side of every table, so all pages state the same thing. */
export const TALLY: Record<HubLabel, string> & Record<string, string> = {
  "Data source": "Reads each tool's local logs plus its quota and billing APIs. No proxy, no SDK.",
  "Tools covered": "111 sources: coding agents, IDE subscriptions and billing APIs",
  "Plan limits": "Yes: live windows (Claude 5-hour and weekly, Codex, Cursor, Copilot and more) with reset countdowns",
  "Multiple machines": "Yes: one agent per machine, merged into one dashboard without double counting",
  "Where data lives": "Self-hosted dashboard; only hourly totals are uploaded",
  "Open source": "No",
  Price: "Free; no sign-in",
  Platforms: "macOS and Linux (amd64 and arm64)",
  "Prompts and code": "Never uploaded. Only counts, cost, model, hour, project folder name, hostname and account label",
  "Spend": "API-equivalent value plus real spend: subscriptions prorated per day and billed API dollars",
  Alerts: "Spend and plan-limit thresholds by email and web push",
  "Detail level": "Hourly totals by provider, account, model, project and machine; no per-session or per-prompt view",
};

type Extra = [label: string, them: string];

function facts(them: Record<HubLabel, string>, extras: Extra[] = []): Competitor["facts"] {
  return [
    ...HUB_COLUMNS.map((label) => ({ label, tally: TALLY[label], them: them[label] })),
    ...extras.map(([label, t]) => ({ label, tally: TALLY[label] ?? "", them: t })),
  ];
}

/** Explains the data-collection category on each page, so readers see why results differ. */
export const CATEGORY_NOTES: Record<string, string> = {
  "local CLI tracker":
    "Local CLI trackers read the usage files your coding tools already write and print reports on the same computer. Nothing has to be uploaded, which is their biggest strength. The trade-off is that each machine is a separate island unless the tool adds its own sync.",
  "desktop/menu-bar app":
    "Desktop and menu-bar apps read the same local session files as CLI trackers and keep the numbers on screen. Some add their own device pairing or sync. Tally does the reading with a background agent and puts the result in a self-hosted dashboard you open from any browser.",
  "LLM observability":
    "LLM observability platforms are built for teams shipping their own LLM apps: you send traces through an SDK, OpenTelemetry, a hook or a proxy, and they store the requests with cost, latency and evaluations. They see only the traffic you route or instrument, and that traffic usually includes the prompts and responses. Tally does not trace requests: it reads usage totals and plan windows your tools already record, and uploads only numbers.",
  "LLM gateway/proxy":
    "An AI gateway sits between your client and the model provider, so every request has to be pointed at it. It then knows exactly what passed through it, and can enforce budgets and keys you define. It cannot see usage you did not route through it, and you run and maintain the gateway. Tally needs no traffic changes: it reads the logs and quota endpoints your tools already have.",
};

export const COMPARISONS: Comparison[] = [
  /* ───────────────────────── ccusage ───────────────────────── */
  {
    slug: "ccusage",
    name: "ccusage",
    url: "https://github.com/ccusage/ccusage",
    category: "local CLI tracker",
    oneLiner: "Open-source CLI that analyzes coding-agent token usage and costs from local data.",
    title: "ccusage alternative: Tally vs ccusage",
    description:
      "Looking for a ccusage alternative? Compare ccusage and Tally for Claude Code and Codex usage: data sources, plan limits, multiple machines, privacy and price.",
    summary:
      "ccusage is the right pick if you want a free, open-source (MIT) CLI that reads Claude Code, Codex and 16 other agents' local logs on one machine and prints daily, monthly, session and 5-hour block reports, with no account. Tally is the alternative when you need one dashboard across several machines and accounts, live plan-limit percentages with reset countdowns and alerts, Cursor and other IDE subscriptions, billed API spend from OpenAI, Anthropic or OpenRouter, and history that outlives each tool's log cleanup. Tally has no sign-in, uploads hourly totals (never prompts or code), runs on macOS and Linux, and is not open source.",
    facts: facts(
      {
        "Data source": "Reads the local usage files coding-agent CLIs write",
        "Tools covered": "18 CLI sources, incl. Claude Code, Codex, OpenCode, Amp, Copilot CLI and Gemini CLI",
        "Plan limits": "Claude Code 5-hour block report (ccusage blocks); polling quota APIs is not described in its README",
        "Multiple machines": "Reads data on the machine it runs on; no sync is described in its README",
        "Where data lives": "Local: terminal tables and JSON output",
        "Open source": "Yes, MIT",
        Price: "Free; runs with npx, no sign-up step",
      },
      [
        ["Detail level", "Daily, weekly, monthly, session and 5-hour block reports; per-model breakdown; project filter for Claude Code"],
        ["Spend", "Estimated USD cost from model pricing data (LiteLLM); --offline uses cached prices"],
        ["Prompts and code", "Reports are built from local files on your computer"],
      ],
    ),
    chooseThemIf: [
      "You want a free, open-source tool you can read and audit (MIT).",
      "You work on one machine and want nothing to leave it, with no account.",
      "You live in the terminal and want daily, monthly, session or 5-hour block tables, or JSON for scripts.",
      "You want a Claude Code statusline integration (beta in ccusage).",
    ],
    chooseTallyIf: [
      "You use Claude Code or Codex on more than one laptop, server or VM and want one merged total.",
      "You want live plan-limit percentages, such as Claude's 5-hour and weekly windows, with reset countdowns, 30 days of history and email or web-push alerts. See [Claude Code usage limits](/guides/claude-code-usage-limits).",
      "You also pay for Cursor, Copilot or other IDE plans, or for API usage on OpenAI, Anthropic or OpenRouter, and want real spend next to API-equivalent value.",
      "You want history kept after Claude Code prunes old transcripts, and a CSV export of everything.",
    ],
    faq: [
      [
        "What is the best ccusage alternative?",
        "It depends on what ccusage is missing for you. For several machines in one self-hosted dashboard with live plan limits and alerts, Tally is built for that. For a local desktop or menu-bar app, CodeBurn and Token Monitor are open-source options. If ccusage already covers your one machine, keep using it.",
      ],
      [
        "Is ccusage free and open source?",
        "Yes. Its README lists an MIT license, and it runs with npx ccusage@latest without installing anything globally. Tally is also free and has no sign-in, but it is not open source.",
      ],
      [
        "Does ccusage track multiple machines?",
        "Its README does not describe syncing between machines; it reads local data on the computer where you run it, with options for custom data paths. Tally runs one agent per machine and merges them in one dashboard without double counting.",
      ],
      [
        "Can I use ccusage and Tally together?",
        "Yes. Both only read the logs Claude Code and other tools already write, so they do not interfere. Many people keep ccusage for quick terminal checks and Tally for the cross-machine view and limit alerts.",
      ],
      [
        "Does Tally upload my prompts like a cloud tool would?",
        "No. Tally uploads only hourly totals: token and request counts, cost in USD, model, hour, project folder name, hostname and account label. Prompts, code, file paths and keys stay on the machine. Run tally sync --dry-run to see the exact payload. Details are in the [privacy policy](/privacy).",
      ],
    ],
    sources: ["https://github.com/ccusage/ccusage"],
    checked: CHECKED,
  },

  /* ───────────────────────── Claude Code Usage Monitor ───────────────────────── */
  {
    slug: "claude-code-usage-monitor",
    name: "Claude Code Usage Monitor",
    url: "https://github.com/Maciek-roboblog/Claude-Code-Usage-Monitor",
    category: "local CLI tracker",
    oneLiner: "Open-source Python terminal monitor for Claude Code's 5-hour usage window, with forecasts and warnings.",
    title: "Tally vs Claude Code Usage Monitor compared",
    description:
      "Claude Code Usage Monitor vs Tally: a live terminal monitor for one Claude Code machine, or one dashboard for every machine and 111 AI tools. Honest comparison.",
    summary:
      "Claude Code Usage Monitor (claude-monitor) is a free, MIT-licensed Python terminal app focused on Claude Code alone: a live view of the 5-hour window with plan presets (Pro, Max5, Max20 or a custom limit learned from your history), burn-rate forecasts, and official rate_limits captured through Claude Code's statusline. Pick it for a live terminal gauge on one machine. Pick Tally when you want Claude Code plus Codex, Cursor and 100+ other tools, every machine merged in one self-hosted dashboard, and email or web-push alerts at limit thresholds. Tally has no sign-in and is not open source.",
    facts: facts(
      {
        "Data source": "Reads Claude Code's local usage data; can capture official rate_limits through a statusline hook",
        "Tools covered": "Claude Code only",
        "Plan limits": "Yes: 5-hour window monitor with Pro, Max5, Max20 and custom presets, forecasts and warnings",
        "Multiple machines": "Not described; can scan several local data directories (--data-paths, WSL discovery)",
        "Where data lives": "Local terminal UI, with an opt-in local usage warehouse",
        "Open source": "Yes, MIT",
        Price: "Free; install with uv, pip or pipx",
      },
      [
        ["Platforms", "Python 3.9+; install docs cover macOS, Linux and Windows"],
        ["Detail level", "Live session view, burn rate and forecasts; warehouse reports by project, model and day (CSV/JSON)"],
      ],
    ),
    chooseThemIf: [
      "You only use Claude Code and want a live, full-screen terminal gauge of the current 5-hour window.",
      "You want forecasts of when you will hit the limit, based on your recent burn rate.",
      "You want an open-source Python tool with no account, and you are fine with one machine.",
      "You are on Windows, which Tally's agent does not support.",
    ],
    chooseTallyIf: [
      "You use Codex, Cursor, Gemini CLI, Copilot or API keys as well as Claude Code. See [Codex](/providers/codex) and [Cursor](/providers/cursor).",
      "You run Claude Code on several machines and want one total, plus per-machine and per-project breakdowns.",
      "You want alerts by email or web push when a plan window or spend crosses a threshold, without keeping a terminal open.",
      "You want the weekly windows as well as the 5-hour one, with 30 days of limit history. See [Claude Code](/providers/claude).",
    ],
    faq: [
      [
        "What is Claude Code Usage Monitor?",
        "An open-source (MIT) Python terminal app, installed as claude-monitor, that shows Claude Code token use in the current 5-hour window with plan presets, burn rate, forecasts and warnings. It can also capture Claude Code's official rate_limits through a statusline hook.",
      ],
      [
        "Does Claude Code Usage Monitor work with Codex or Cursor?",
        "Its README describes it as a companion for Claude Code only. Tally covers Claude Code, Codex, Cursor, Gemini CLI, Copilot and 100+ other providers in one dashboard.",
      ],
      [
        "How does Tally show the Claude 5-hour limit?",
        "Tally's agent reads the 5-hour and weekly windows that Claude reports for your account and shows them as percent used with a reset countdown, 30 days of history and threshold alerts. The [Claude Code usage limits guide](/guides/claude-code-usage-limits) explains each window.",
      ],
      [
        "Which one is more private?",
        "Claude Code Usage Monitor keeps everything on your machine. Tally uploads hourly totals (counts, cost, model, hour, project folder name, hostname, account label) but never prompts, code, file paths or keys. If nothing may leave the machine, use a local tool.",
      ],
    ],
    sources: ["https://github.com/Maciek-roboblog/Claude-Code-Usage-Monitor"],
    checked: CHECKED,
  },

  /* ───────────────────────── CodeBurn ───────────────────────── */
  {
    slug: "codeburn",
    name: "CodeBurn",
    url: "https://github.com/getagentseal/codeburn",
    category: "desktop/menu-bar app",
    oneLiner: "Free, local, MIT-licensed tracker for AI coding token usage and cost across 42 tools, with a CLI, desktop app and menu bar.",
    title: "CodeBurn alternative: Tally vs CodeBurn",
    description:
      "CodeBurn vs Tally: two ways to track Claude Code, Codex and Cursor cost. Compare data sources, plan limits, multi-machine sync, privacy, platforms and price.",
    summary:
      "CodeBurn is a free, MIT-licensed local tracker with no account: it reads the session files of 42 AI coding tools, prices them, and breaks cost down by tool, model, project, git branch and task, with live 5-hour and weekly quotas, a waste finder, a desktop app and a menu bar. It is the better choice for deep per-session analysis on your own computers, including Windows. Tally is the alternative when you want a self-hosted dashboard you can open from anywhere, machines merged across different networks (CodeBurn pairs devices on the same local network), billed API spend from provider billing APIs, and email or web-push alerts. Tally has no sign-in and is not open source.",
    facts: facts(
      {
        "Data source": "Reads the session files your tools already write; no wrapper, proxy or API keys",
        "Tools covered": "42 AI coding tools, incl. Claude Code, Codex, Cursor and Gemini",
        "Plan limits": "Yes: codeburn quota reads live 5-hour, weekly and monthly windows with the logins on your machine",
        "Multiple machines": "Yes, on the same local network: pair devices with a PIN (codeburn share --pair)",
        "Where data lives": "Local: CLI, desktop app, menu bar or tray, GNOME and VS Code extensions",
        "Open source": "Yes, MIT",
        Price: "Free; no account and no paid tier, per its README",
      },
      [
        ["Platforms", "macOS, Windows and Linux (GNOME extension)"],
        ["Detail level", "Per session and per turn, by project, model, git branch and task type; waste finder (codeburn optimize)"],
        ["Spend", "API-rate cost from LiteLLM prices; Cursor, Kiro and some Copilot sessions are estimated from content length"],
      ],
    ),
    chooseThemIf: [
      "You want an open-source tracker with no account at all.",
      "You want per-session, per-turn and per-branch cost, task categories, or the codeburn optimize waste report.",
      "You are on Windows, or you want a desktop app, menu bar, tray or VS Code status bar.",
      "Your machines share one local network and pairing them is enough.",
    ],
    chooseTallyIf: [
      "Your machines are on different networks (a laptop, a cloud VM, a work server) and you want them merged without pairing.",
      "You want a self-hosted web dashboard you can check from a phone or any browser, with email and web-push alerts.",
      "You pay for API usage and want real billed dollars from OpenAI, Anthropic, OpenRouter, AWS Bedrock or Azure next to subscription value. See [tracking AI spend across tools](/guides/track-ai-spend-across-tools).",
      "You use Cursor and want the usage events Cursor itself reports, with their cost. See [Cursor](/providers/cursor).",
    ],
    faq: [
      [
        "Is CodeBurn free?",
        "Yes. Its README says it is MIT licensed with no account, no paid tier and no feature held back. Tally is also free and has no sign-in, but it is not open source.",
      ],
      [
        "Can CodeBurn combine several machines?",
        "Yes, on the same local network: you pair a second machine with a PIN and codeburn devices shows combined totals. Tally merges machines anywhere with internet access, because each agent uploads hourly totals to the self-hosted dashboard.",
      ],
      [
        "Which is better for Claude Code limits?",
        "Both read the live 5-hour and weekly windows with the login already on your machine. CodeBurn shows them locally and can cap Claude Code sessions with hooks; Tally keeps 30 days of limit history and sends email or web-push alerts at thresholds you set.",
      ],
      [
        "Does Tally show per-session or per-prompt cost like CodeBurn?",
        "No. Tally stores hourly totals by provider, account, model, project and machine. If you need to see which turn of a session was expensive, CodeBurn is the better tool.",
      ],
    ],
    sources: ["https://github.com/getagentseal/codeburn", "https://codeburn.app/docs"],
    checked: CHECKED,
  },

  /* ───────────────────────── Token Monitor ───────────────────────── */
  {
    slug: "token-monitor",
    name: "Token Monitor",
    url: "https://github.com/Javis603/token-monitor",
    category: "desktop/menu-bar app",
    oneLiner: "Open-source desktop widget for token usage and AI tool limits across 47+ coding tools, with self-hosted multi-device sync.",
    title: "Token Monitor alternative: Tally vs Token Monitor",
    description:
      "Token Monitor vs Tally: a local desktop widget with self-hosted sync, or a background agent with a self-hosted dashboard. Tools, limits, machines, privacy compared.",
    summary:
      "Token Monitor is an MIT-licensed desktop app for Windows, macOS and Linux that shows token usage and AI tool limits for 47+ coding tools in a window, the menu bar, the MacBook notch or the screen edge. It syncs devices through a hub you host yourself (on one of your machines, a Node CLI or a Cloudflare Worker) or iCloud Drive, and has a headless agent for servers. Pick it if you want an on-screen widget, Windows support or a fully self-hosted setup. Pick Tally if you want a dashboard you host yourself, a web dashboard from any browser, 111 sources including billing APIs, and email or web-push alerts. Tally has no sign-in and is not open source.",
    facts: facts(
      {
        "Data source": "Reads each tool's local logs, plus provider limit and balance checks",
        "Tools covered": "47+ AI coding tools, incl. Claude Code, Codex, Cursor, Copilot and OpenRouter",
        "Plan limits": "Yes: session, daily, weekly, billing and credit windows for 30+ providers, multiple accounts",
        "Multiple machines": "Yes: self-hosted hub (in-app, Node CLI or Cloudflare Worker) or iCloud Drive; headless agent for servers",
        "Where data lives": "Local-first desktop app; sync goes through a hub you run",
        "Open source": "Yes, MIT",
        Price: "Open source; no pricing stated in its README",
      },
      [
        ["Platforms", "Windows 10+, macOS 12+, Linux x64"],
        ["Detail level", "Breakdowns by tool, device, model, session or project; per-prompt detail read locally and not synced"],
        ["Prompts and code", "Prompts, responses, source code and file contents stay on your machine, per its README"],
      ],
    ),
    chooseThemIf: [
      "You want an always-visible widget: menu bar, tray, notch panel or screen-edge dock.",
      "You are on Windows, which Tally's agent does not support.",
      "You want multi-device sync that runs entirely on infrastructure you control.",
      "You want per-session and per-prompt token detail, or one-click Codex account switching.",
    ],
    chooseTallyIf: [
      "You want machines merged without hosting or keeping a hub running (Token Monitor's in-app hub stops when you quit the app on that machine).",
      "You want a web dashboard you can open from any browser, plus email and web-push alerts.",
      "You want API spend from billing APIs (OpenAI, Anthropic, OpenRouter, AWS Bedrock, Azure OpenAI and dozens of gateways) next to subscription value.",
      "You prefer a background agent on servers and laptops with no desktop UI to run.",
    ],
    faq: [
      [
        "Does Token Monitor sync across machines?",
        "Yes. Its README describes a hub you host on one always-on machine, a Node CLI hub or a Cloudflare Worker, or iCloud Drive on macOS, plus a headless agent for servers, SSH hosts and WSL. Tally syncs to a dashboard you host yourself, on one of your own machines or a tailnet.",
      ],
      [
        "Is Token Monitor open source?",
        "Yes, MIT. Tally is not open source; it is a free hosted service with an agent you install on each machine.",
      ],
      [
        "Which tracks plan limits better?",
        "Both read live provider limits. Token Monitor shows them on screen, across many accounts. Tally shows them as percent used with reset countdowns, keeps 30 days of history and alerts you by email or web push. See [Claude Code](/providers/claude) and [Codex](/providers/codex).",
      ],
      [
        "Can I use Token Monitor on Windows and Tally on Linux?",
        "Yes, they do not conflict: both only read the logs and limit endpoints your tools already have. Tally runs on macOS and Linux only.",
      ],
    ],
    sources: ["https://github.com/Javis603/token-monitor"],
    checked: CHECKED,
  },

  /* ───────────────────────── OpenUsage ───────────────────────── */
  {
    slug: "openusage",
    name: "OpenUsage",
    url: "https://openusage.sh",
    category: "local CLI tracker",
    oneLiner: "Open-source terminal dashboard for usage, spend, quotas and rate limits across 37 AI coding tools and API platforms.",
    title: "OpenUsage alternative: Tally vs OpenUsage",
    description:
      "OpenUsage vs Tally: a local terminal dashboard for quotas and spend, or a self-hosted dashboard across machines. Data sources, tools, limits and privacy compared.",
    summary:
      "OpenUsage (openusage.sh) is an MIT-licensed terminal dashboard that auto-detects your AI coding tools and API keys and shows spend, quotas, resets, rate limits, tokens and burn rate in one screen, with tmux and Claude Code statusline integrations and local SQLite history. It runs on macOS, Linux and Windows with no hosted backend. Pick it if you want everything in your terminal on one workstation. Pick Tally if you want several machines and accounts merged in a self-hosted web dashboard, 111 sources, real spend with subscriptions prorated, and email or web-push alerts. Tally has no sign-in and is not open source.",
    facts: facts(
      {
        "Data source": "Auto-detects local tool data and API keys; optional daemon and hooks for Claude Code, Codex and OpenCode",
        "Tools covered": "37 providers: coding agents, CLIs, IDE tools, API platforms and Ollama",
        "Plan limits": "Yes: quotas, resets and rate limits where the provider exposes them",
        "Multiple machines": "Not described; it runs on your workstation",
        "Where data lives": "Local: terminal UI and a SQLite history file",
        "Open source": "Yes, MIT",
        Price: "Open source; no pricing stated on its site",
      },
      [
        ["Platforms", "macOS, Linux and Windows binaries; Homebrew on macOS"],
        ["Detail level", "Live tiles, model breakdowns, daily, weekly, session and billing-block reports; JSON/CSV export and Prometheus metrics"],
      ],
    ),
    chooseThemIf: [
      "You want a live terminal dashboard next to your agent, or usage in your tmux status bar.",
      "You want API-key rate limits (RPM/TPM) for OpenAI, Anthropic, Groq and others alongside coding-tool quotas.",
      "You want open source with local history and no hosted service.",
      "You are on Windows.",
    ],
    chooseTallyIf: [
      "You work on several machines and want one merged view, with per-machine breakdowns.",
      "You want a dashboard you can open from any browser and alerts by email or web push.",
      "You want real spend, with subscriptions prorated per day and billed API dollars, next to API-equivalent value. See [is your AI subscription worth it](/guides/is-your-ai-subscription-worth-it).",
      "You use providers outside OpenUsage's list; Tally covers 111.",
    ],
    faq: [
      [
        "What is OpenUsage?",
        "OpenUsage (openusage.sh) is an open-source, MIT-licensed terminal dashboard that tracks spend, quotas, rate limits and model usage across AI coding tools and API platforms. Its site says data stays on your machine in a local SQLite database.",
      ],
      [
        "Does OpenUsage track multiple machines?",
        "Its site and README describe a local dashboard on your workstation and do not describe syncing machines. Tally is built for that: one agent per machine, one merged dashboard.",
      ],
      [
        "Is OpenUsage.sh the same as OpenUsage.ai?",
        "No. OpenUsage.sh publishes its own comparison saying they are different products: OpenUsage.sh is a terminal-first dashboard, OpenUsage.ai a macOS menu-bar limits tracker. This page compares Tally with OpenUsage.sh.",
      ],
      [
        "Which is better for Codex and Claude limits?",
        "Both show live quota windows with reset times. OpenUsage shows them in the terminal; Tally adds 30 days of history, every machine and account in one place, and threshold alerts. See [tracking Codex usage limits](/guides/track-codex-usage-limits).",
      ],
    ],
    sources: [
      "https://openusage.sh/",
      "https://github.com/janekbaraniewski/openusage",
      "https://openusage.sh/docs/openusage-sh-vs-openusage-ai",
    ],
    checked: CHECKED,
  },

  /* ───────────────────────── AIUsage ───────────────────────── */
  {
    slug: "aiusage",
    name: "AIUsage",
    url: "https://github.com/juliantanx/aiusage",
    category: "local CLI tracker",
    oneLiner: "Open-source, local-first CLI and web dashboard for tokens, cost and sessions across 20+ AI coding tools.",
    title: "AIUsage alternative: Tally vs AIUsage",
    description:
      "AIUsage vs Tally for tracking AI coding usage: a local Node.js dashboard with optional sync, or a self-hosted dashboard fed by an agent on each machine.",
    summary:
      "AIUsage is an MIT-licensed Node.js tool that parses the logs of 20+ AI coding tools into a local web dashboard (tokens, cost, sessions, models, projects, tool calls and quota pressure) with no account. Sync between your devices is optional, through GitHub, S3, R2, MinIO or AIUsage Cloud, and an opt-in public leaderboard takes aggregate totals only. Pick it if you want local-first tracking you can sync through storage you own, on Windows too. Pick Tally if you want a background agent that syncs on its own, live plan windows with alerts, billing-API spend and 111 sources. Tally has no sign-in and is not open source.",
    facts: facts(
      {
        "Data source": "Parses local AI tool logs into a local database (~/.aiusage)",
        "Tools covered": "20+ AI coding tools, incl. Claude Code, Codex, OpenCode, Cursor and Copilot",
        "Plan limits": "Shows quota pressure in its dashboard",
        "Multiple machines": "Optional sync through GitHub, S3, R2, MinIO or AIUsage Cloud",
        "Where data lives": "Local web dashboard on 127.0.0.1; synced copies where you configure them",
        "Open source": "Yes, MIT",
        Price: "Open source; local use needs no account",
      },
      [
        ["Platforms", "Node.js 20+ on macOS, Linux or Windows; Docker image"],
        ["Detail level", "Tokens, cost, sessions, models, projects and tool calls; CSV export"],
        ["Prompts and code", "Local parsing and dashboards do not upload prompts, completions, code or file paths, per its README"],
      ],
    ),
    chooseThemIf: [
      "You want a local web dashboard with no account, and optional sync through a GitHub repo or bucket you own.",
      "You want session and tool-call detail, or a public leaderboard.",
      "You are on Windows, or you want to run it in Docker.",
      "You prefer open-source software.",
    ],
    chooseTallyIf: [
      "You want sync that just runs: a background service on each machine uploads hourly totals, no storage to set up.",
      "You want live plan windows (Claude 5-hour and weekly, Codex, Cursor) with reset countdowns and threshold alerts by email or web push.",
      "You want real billed API spend from OpenAI, Anthropic, OpenRouter and other billing APIs, not only estimates from logs.",
      "You want one place for multiple accounts per provider, with personal and work accounts renamed or hidden.",
    ],
    faq: [
      [
        "Is AIUsage free?",
        "AIUsage is open source under MIT and local use needs no account. Its optional AIUsage Cloud sync and leaderboard need device authorization. Tally is free and has no sign-in.",
      ],
      [
        "How does AIUsage sync devices?",
        "Optionally, through a GitHub repository (via a GitHub App), S3, R2, MinIO, or AIUsage Cloud after you authorize the device. Tally syncs every machine to its self-hosted dashboard automatically once you run tally login.",
      ],
      [
        "Does either upload my prompts?",
        "Neither does by default. AIUsage's README says local parsing and dashboards do not upload prompts, completions, code or file paths. Tally uploads only hourly totals and a few labels; run tally sync --dry-run to see the payload.",
      ],
    ],
    sources: ["https://github.com/juliantanx/aiusage"],
    checked: CHECKED,
  },

  /* ───────────────────────── Helicone ───────────────────────── */
  {
    slug: "helicone",
    name: "Helicone",
    url: "https://www.helicone.ai",
    category: "LLM observability",
    oneLiner: "Open-source AI gateway and LLM observability platform for teams building LLM apps.",
    title: "Tally vs Helicone: coding-tool usage vs LLM observability",
    description:
      "Helicone vs Tally: an AI gateway that logs the LLM requests your app sends, or a tracker for your own AI coding subscriptions and limits. Which do you need?",
    summary:
      "Helicone and Tally solve different problems. Helicone is an open-source (Apache 2.0) AI gateway and observability platform for developers building LLM apps: you point your app's baseURL at Helicone, and it logs each request with cost and latency, adds routing, fallbacks and prompt management, and runs in Helicone's cloud or self-hosted. Tally is for personal and team AI coding usage: it reads the logs and quota endpoints Claude Code, Codex, Cursor and 100+ other tools already have, shows plan limits and real spend, and uploads only hourly totals, never prompts. Use Helicone to monitor your product's LLM calls; use Tally to see what your coding tools use and cost.",
    facts: facts(
      {
        "Data source": "Proxy: requests go through its AI gateway (change baseURL), or async logging via OpenLLMetry",
        "Tools covered": "Any app or framework that calls 100+ models through it (OpenAI, Anthropic, LangChain, Vercel AI SDK and more)",
        "Plan limits": "Not among its listed features; it tracks the requests it sees",
        "Multiple machines": "Yes, for any client that routes requests through it",
        "Where data lives": "Helicone Cloud or self-hosted (Docker Compose)",
        "Open source": "Yes, Apache 2.0",
        Price: "Free tier of 10k requests a month; see their pricing for more",
      },
      [
        ["Prompts and code", "Logs the requests sent through it; prompt management and datasets are features"],
        ["Claude Code", "Documented by setting ANTHROPIC_BASE_URL to Helicone's Anthropic proxy (a maintained, older integration)"],
      ],
    ),
    chooseThemIf: [
      "You are building an LLM application and need request logs, cost and latency per call, evaluations or prompt versioning.",
      "You want an AI gateway with one API key for many models, routing and automatic fallbacks.",
      "You want to self-host an open-source observability stack.",
      "You need the full request and response for debugging.",
    ],
    chooseTallyIf: [
      "You want to see what Claude Code, Codex, Cursor or Copilot subscriptions use and cost, without routing their traffic anywhere.",
      "You want live plan limits such as Claude's 5-hour and weekly windows with reset countdowns. See [Claude Code usage limits](/guides/claude-code-usage-limits).",
      "Your prompts and code must not leave the machine: Tally uploads only hourly totals.",
      "You want real spend: subscriptions prorated per day plus billed API dollars across providers.",
    ],
    faq: [
      [
        "Helicone vs Langfuse vs a local tracker: which is best for personal AI coding costs?",
        "For personal coding-tool costs, a tracker that reads your tools' own logs is the better fit, because Helicone and Langfuse only see traffic you route through them or instrument, and they are built to log the requests themselves. Local CLIs such as ccusage keep everything on one machine; Tally adds every machine, live plan limits and real spend in one dashboard.",
      ],
      [
        "Can Helicone track Claude Code?",
        "Its docs show routing Claude Code through Helicone by setting ANTHROPIC_BASE_URL to Helicone's Anthropic proxy with your Helicone key; the page notes that integration is maintained but no longer actively developed. Tally reads Claude Code's local transcripts and plan windows with no change to how Claude Code connects.",
      ],
      [
        "Is Helicone free?",
        "Its README mentions a free tier of 10k requests a month with no credit card, and it is open source under Apache 2.0 for self-hosting. See helicone.ai/pricing for current plans. Tally is free.",
      ],
      [
        "Does Tally replace Helicone for my app?",
        "No. Tally does not trace or log your application's LLM requests. If you ship an LLM product, use an observability tool like Helicone; Tally covers the AI tools you use to write code and the API bills behind them.",
      ],
    ],
    sources: ["https://github.com/Helicone/helicone", "https://docs.helicone.ai/integrations/anthropic/claude-code"],
    checked: CHECKED,
  },

  /* ───────────────────────── Langfuse ───────────────────────── */
  {
    slug: "langfuse",
    name: "Langfuse",
    url: "https://langfuse.com",
    category: "LLM observability",
    oneLiner: "Open-source platform to trace, evaluate and monitor LLM applications, cloud or self-hosted.",
    title: "Tally vs Langfuse: AI coding costs vs LLM tracing",
    description:
      "Langfuse vs Tally: full LLM traces with prompts and evaluations, or hourly usage totals and plan limits for your AI coding tools. What each one is built for.",
    summary:
      "Langfuse is an open-source (MIT outside its ee folders) platform for tracing, evaluating and debugging LLM applications, available as Langfuse Cloud or self-hosted. It can also trace Claude Code through a hook that reads each session transcript and sends prompts, responses and tool calls to your Langfuse project, which is ideal for inspecting agent behaviour. Tally is a usage and cost tracker: it uploads only hourly totals (no prompts or code) for Claude Code, Codex, Cursor and 100+ other tools, adds live plan limits and real spend, and merges every machine. Use Langfuse to see what an agent did; use Tally to see what your tools use and cost.",
    facts: facts(
      {
        "Data source": "SDK and OpenTelemetry tracing; a Claude Code hook that sends session transcripts as traces",
        "Tools covered": "Apps instrumented with its SDKs or integrations (OpenAI, LangChain, LlamaIndex, LiteLLM, Vercel AI SDK and more)",
        "Plan limits": "Not among its listed features",
        "Multiple machines": "Yes, anything that sends traces to your project",
        "Where data lives": "Langfuse Cloud or self-hosted (Docker Compose, Kubernetes, Terraform)",
        "Open source": "Yes, MIT except the ee folders",
        Price: "Cloud free tier, no credit card; see their pricing for more",
      },
      [
        ["Prompts and code", "The Claude Code integration sends prompts, responses and tool inputs and outputs to Langfuse"],
        ["Claude Code", "Plugin or Stop hook, opt-in per project, needs Langfuse API keys and Python or uv"],
      ],
    ),
    chooseThemIf: [
      "You build LLM applications and need traces, evaluations, datasets and prompt management.",
      "You want to inspect what a coding agent did turn by turn: prompts, tool calls and outputs.",
      "You want an open-source platform you can self-host.",
      "Your team already runs Langfuse for production apps.",
    ],
    chooseTallyIf: [
      "You want usage and cost for coding tools without sending prompts or code anywhere.",
      "You use Codex, Cursor, Copilot or Gemini CLI as well as Claude Code and want them in one view with no per-project setup.",
      "You want live plan limits (Claude 5-hour and weekly, Codex, Cursor) with alerts. See [Codex](/providers/codex).",
      "You want subscription value against real spend: prorated subscriptions plus billed API dollars.",
    ],
    faq: [
      [
        "Can Langfuse track Claude Code usage?",
        "Yes. Langfuse documents a Claude Code plugin that runs as a hook, reads each session transcript and sends turns, generations with tokens and cost, and tool calls to Langfuse. That includes your prompts and responses. Tally tracks Claude Code usage and cost without uploading any of that content. See [how to track Claude Code usage](/guides/track-claude-code-usage).",
      ],
      [
        "Is Langfuse open source?",
        "Yes. Its repository is MIT licensed except for the ee folders, and it can be self-hosted with Docker Compose or Kubernetes. Tally is not open source.",
      ],
      [
        "Should I use Langfuse or Tally for personal AI coding costs?",
        "If you want totals, limits and spend across your coding tools, Tally fits better and keeps prompts on your machine. If you want to debug agent behaviour in detail, Langfuse's traces are the better tool. They can run side by side.",
      ],
    ],
    sources: ["https://github.com/langfuse/langfuse", "https://langfuse.com/integrations/developer-tools/claude-code"],
    checked: CHECKED,
  },

  /* ───────────────────────── LiteLLM ───────────────────────── */
  {
    slug: "litellm",
    name: "LiteLLM",
    url: "https://docs.litellm.ai",
    category: "LLM gateway/proxy",
    oneLiner: "Open-source AI gateway and Python SDK that calls 100+ LLM providers in the OpenAI format, with spend tracking and budgets.",
    title: "Tally vs LiteLLM: usage tracker vs AI gateway",
    description:
      "LiteLLM vs Tally: a self-hosted AI gateway that tracks spend on traffic you route through it, or an agent that reads your AI tools' own usage logs and limits.",
    summary:
      "LiteLLM is an open-source AI gateway (and Python SDK) that gives one OpenAI-format API for 100+ providers, with virtual keys, spend tracking per key, user or team, budgets, guardrails and load balancing. Its docs show routing Claude Code, Codex and Copilot through it, including Claude subscriptions, which suits platform teams that want central control. It only sees traffic you route through it, and you run the gateway (its dashboard needs PostgreSQL). Tally changes nothing about how your tools connect: it reads their local logs, quota and billing APIs on each machine, shows the providers' own plan windows, and uploads only hourly totals. Use LiteLLM to control and meter traffic; use Tally to observe usage you already have.",
    facts: facts(
      {
        "Data source": "Gateway: clients send requests to the LiteLLM proxy, which forwards them and records spend",
        "Tools covered": "100+ LLM providers; coding tools that can be pointed at the proxy (Claude Code, Codex, Copilot, Gemini CLI; Cursor best effort)",
        "Plan limits": "Budgets and rate limits you define on the gateway",
        "Multiple machines": "Yes, any client that routes through your gateway",
        "Where data lives": "Self-hosted gateway; PostgreSQL for the dashboard, keys and logs",
        "Open source": "Yes, MIT outside the enterprise directory",
        Price: "Open source; enterprise license sold separately (see their site)",
      },
      [
        ["Cursor", "Requests come from Cursor's servers, so the proxy must be reachable from the internet; Cursor CLI cannot target LiteLLM"],
        ["Setup", "Run the proxy, then reconfigure each tool's base URL and key"],
      ],
    ),
    chooseThemIf: [
      "You run an AI platform for a team and want every request to go through one gateway with virtual keys and budgets.",
      "You want to call many providers through one OpenAI-compatible API, with load balancing and fallbacks.",
      "You need guardrails, central authentication or spend per user and team on the traffic you route.",
      "You are comfortable hosting and maintaining the proxy and its database.",
    ],
    chooseTallyIf: [
      "You want usage and cost without changing how Claude Code, Codex or Cursor connect, and without running a server.",
      "You want the providers' own plan windows (Claude 5-hour and weekly, Codex, Cursor) with reset countdowns, not only budgets you set.",
      "You use tools that cannot be routed through a proxy, such as Cursor CLI, and still want them counted. See [Cursor](/providers/cursor).",
      "You want prompts and code never to pass through or be stored by another service.",
    ],
    faq: [
      [
        "Can LiteLLM track Claude Code and Codex usage?",
        "Yes, if you route them through the LiteLLM proxy. Its docs cover Claude Code with API keys or a Claude subscription, and Codex and Copilot subscriptions, then track spend per key, user, team or coding tool. Usage that does not go through the proxy is not counted.",
      ],
      [
        "Does Tally need a proxy or base URL change?",
        "No. Tally reads the logs and quota endpoints your tools already have, so nothing about how they connect changes. Install the agent and run tally login.",
      ],
      [
        "Is LiteLLM open source?",
        "Yes. Its repository is MIT licensed outside the enterprise directory, and there is a separate commercial enterprise license. Tally is not open source but is free to use.",
      ],
      [
        "Can I use LiteLLM and Tally together?",
        "Yes. A team can meter routed API traffic in LiteLLM while each developer uses Tally for subscriptions, plan limits and machines the gateway does not see.",
      ],
    ],
    sources: [
      "https://github.com/BerriAI/litellm",
      "https://docs.litellm.ai/docs/tutorials/claude_code_max_subscription",
      "https://docs.litellm.ai/docs/tutorials/cost_tracking_coding",
      "https://docs.litellm.ai/docs/tutorials/cursor_integration",
    ],
    checked: CHECKED,
  },
];

export function getComparison(slug: string): Comparison | undefined {
  return COMPARISONS.find((c) => c.slug === slug);
}

/* ───────────────────────── /compare hub ───────────────────────── */

export const HUB = {
  title: "Best tools to track AI coding usage and cost (2026)",
  metaTitle: "Best AI coding usage and cost trackers (2026)",
  description:
    "Compare tools to track Claude Code, Codex and Cursor usage and cost: ccusage, CodeBurn, Token Monitor, OpenUsage, Helicone, Langfuse, LiteLLM and Tally.",
  intro:
    "The best tool depends on where your usage happens. For one machine and no account, an open-source local tracker such as ccusage (CLI) or CodeBurn (desktop and menu bar) reads your coding tools' own logs and keeps everything local. For several machines, accounts and tools in one self-hosted dashboard with live plan limits and alerts, Tally reads the same logs plus quota and billing APIs and uploads only hourly totals. Helicone, Langfuse and LiteLLM are built for a different job: observing or routing the LLM calls of apps you build, which means they only see traffic sent through them.",
  pick: [
    "One machine, terminal, no account: [ccusage](/compare/ccusage). Claude Code only, with a live 5-hour gauge: [Claude Code Usage Monitor](/compare/claude-code-usage-monitor).",
    "Local desktop or menu-bar app with deep per-session analysis: [CodeBurn](/compare/codeburn). On-screen widget with self-hosted multi-device sync: [Token Monitor](/compare/token-monitor).",
    "Terminal dashboard for quotas and API rate limits: [OpenUsage](/compare/openusage). Local web dashboard with sync through storage you own: [AIUsage](/compare/aiusage).",
    "Many machines and accounts in one self-hosted dashboard, live plan limits with email and web-push alerts, billed API spend, 111 sources: Tally. It is free with no sign-in, runs on macOS and Linux, and is not open source.",
    "Request logs, traces and evaluations for an LLM app you are building: [Helicone](/compare/helicone) or [Langfuse](/compare/langfuse). A gateway to route and budget a team's API traffic: [LiteLLM](/compare/litellm).",
  ],
  faq: [
    [
      "What are the best alternatives to ccusage?",
      "CodeBurn and Token Monitor are open-source local apps with menu-bar views and live plan limits; OpenUsage and AIUsage are open-source local dashboards; Claude Code Usage Monitor is a Claude-only terminal monitor. Tally is the self-hosted option that merges every machine and account with plan-limit alerts.",
    ],
    [
      "How can I monitor Claude Code, Codex and Cursor usage in one place?",
      "Use a tracker that reads each tool's own logs and quota endpoints. Tally does this for 111 sources across all your machines in one dashboard. CodeBurn, Token Monitor, OpenUsage and AIUsage also cover all three locally.",
    ],
    [
      "Which AI usage trackers do not upload my prompts?",
      "Local tools such as ccusage, CodeBurn, Token Monitor, OpenUsage, AIUsage and Claude Code Usage Monitor keep data on your machine by default. Tally uploads only hourly totals and a few labels, never prompts, code, file paths or keys. Observability tools such as Helicone and Langfuse are built to log the requests they see; Langfuse's Claude Code integration sends prompts and responses.",
    ],
    [
      "Helicone vs Langfuse vs local trackers for personal AI coding costs?",
      "For personal coding-tool costs, use a tracker that reads your tools' logs: it sees subscription usage and plan limits with no traffic changes. Helicone and Langfuse are better for instrumenting LLM apps you build, and only see traffic routed through them or instrumented with them.",
    ],
    [
      "Can a proxy like LiteLLM track my Claude Max or Cursor usage?",
      "Only usage you route through it. LiteLLM documents routing Claude Code (including Claude subscriptions) and Codex through its gateway, while Cursor is best effort and Cursor CLI cannot use it. Tally reads usage and plan windows directly, with no routing.",
    ],
    [
      "Is Tally open source?",
      "No. Tally is a free hosted service with an agent you install on each macOS or Linux machine. If you need open source, ccusage, CodeBurn, Token Monitor, OpenUsage and AIUsage are MIT licensed.",
    ],
  ] as [string, string][],
};
