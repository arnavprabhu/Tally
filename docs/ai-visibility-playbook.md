# AI visibility playbook (things only a human can do)

> **Historical (2026-10-27).** Recorded when Tally was a public site. It is now
> Tailscale-only at https://tally.example.com, so public discoverability and
> these outreach steps no longer apply as written. Kept as a record; the URLs below point
> at the current host.

Context: an AI-visibility check on 2026-10-27 (String) asked ChatGPT, Claude, Perplexity,
Gemini and Google AI Overviews 11 buyer questions. Tally came up in none of the answers. The
site work is done: /providers, /guides, /compare, /about, /how-it-works and /llms.txt. What
AI assistants still lack is other sites that mention Tally, because they mostly repeat
roundup articles, Reddit, GitHub and YouTube. Everything below needs a person.

Always say you're the maker. Never post the same text twice. Answer the question first.

## 1. Roundup articles (cited for "best free AI spend dashboards")

Pages the AIs used: nops.io/blog/ai-cost-observability, amnic.com/blogs/ai-cost-tracking-tools,
zylo.com/blog/best-ai-cost-management-tools, shipyard.build/blog/claude-code-track-usage.
Find the author or a contact form on each page, then send something like this:

> Subject: A free option for your AI cost tracking roundup
>
> Hi <name>, I read your "<article title>". Most of the tools in it track API traffic for apps.
> Your readers who pay for Claude Max, Cursor or Codex subscriptions can't see that usage
> with a proxy or SDK.
>
> I built Tally (https://tally.example.com), a free tracker for AI coding tools. It reads
> the local usage logs and quota APIs of 111 tools (Claude Code, Codex, Cursor, Gemini CLI,
> Copilot, OpenRouter, the OpenAI/Anthropic APIs…). It shows tokens, API-equivalent cost,
> real subscription spend and live plan limits (Claude's 5-hour and weekly windows) across
> machines. Only hourly totals are uploaded, never prompts or code.
>
> If it fits, I'd be glad to be listed as the free option for coding tools. I'm happy to
> answer questions or give you a walkthrough.
> Arnav

## 2. Reddit / dev.to answers (Reddit is the 2nd most-cited source)

Search r/ClaudeAI, r/ClaudeCode, r/cursor, r/ChatGPTCoding and r/LocalLLaMA for threads on
"Claude Max worth it", "track Claude Code usage", "5 hour limit", "ccusage" and "multiple
machines". Answer the question first, then mention Tally in one line:

> You can work it out from the local logs. Claude Code writes token counts to
> ~/.claude/projects/*.jsonl. Price input/output/cache tokens at API list prices and compare
> that to your plan price prorated per day. Above 1× the plan pays for itself.
> (Disclosure: I built Tally, a free tool that does this automatically across machines and
> also shows the 5-hour/weekly limit countdowns: https://tally.example.com/guides/is-your-ai-subscription-worth-it)

## 3. Listings and launches

- Show HN: "Show HN: Tally – track Claude Code, Codex and Cursor usage, cost and limits across machines"
- Product Hunt (developer tools)
- Pull requests to awesome lists: awesome-claude-code, awesome-ai-coding-tools, awesome-llmops (cost section)
- A public GitHub repo, even docs-only (README plus the provider docs), would help the most:
  AI assistants cite GitHub constantly for this category, and ccusage and the other tools
  they name all have one. (The repo is private today.)
- A 2–3 minute YouTube walkthrough ("track Claude Code usage and limits"). YouTube was the
  most-used source in the check.

## 4. Search consoles

- Google Search Console and Bing Webmaster Tools: verify the site (set
  `GOOGLE_SITE_VERIFICATION` / `BING_SITE_VERIFICATION` in `web/.env.local`, then rebuild) and submit
  https://tally.example.com/sitemap.xml. ChatGPT search uses Bing's index.

## 5. Re-check

Run the same visibility check again in 3–4 weeks, once the new pages are indexed.
