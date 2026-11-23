import type { MetadataRoute } from "next";
import { absUrl } from "@/lib/seo";

// Search and AI crawlers are welcome on every public page. AI crawlers get their own
// group (a named group replaces `*` for that bot, so the private paths are repeated).
const PRIVATE = ["/dashboard", "/device", "/api/"];
const PUBLIC_API = ["/api/pricing"];

const AI_AGENTS = [
  "GPTBot",
  "OAI-SearchBot",
  "ChatGPT-User",
  "ClaudeBot",
  "Claude-SearchBot",
  "Claude-User",
  "anthropic-ai",
  "PerplexityBot",
  "Perplexity-User",
  "Google-Extended",
  "Applebot-Extended",
  "Amazonbot",
  "meta-externalagent",
  "DuckAssistBot",
  "MistralAI-User",
  "cohere-ai",
  "CCBot",
];

export default function robots(): MetadataRoute.Robots {
  // The staging Worker is a test copy: keep every crawler out.
  if (process.env.TALLY_ENV === "staging") return { rules: [{ userAgent: "*", disallow: "/" }] };
  return {
    rules: [
      { userAgent: "*", allow: ["/", ...PUBLIC_API], disallow: PRIVATE },
      { userAgent: AI_AGENTS, allow: ["/", "/llms.txt", "/llms-full.txt", ...PUBLIC_API], disallow: PRIVATE },
    ],
    sitemap: absUrl("/sitemap.xml"),
  };
}
