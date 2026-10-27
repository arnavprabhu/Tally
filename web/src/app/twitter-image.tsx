import { ogImage, OG_SIZE } from "@/lib/og";

export const alt = "Tally — AI usage & cost tracker for Claude Code, Codex, Cursor and 100+ tools";
export const size = OG_SIZE;
export const contentType = "image/png";

export default function Image() {
  return ogImage({
    eyebrow: "AI usage & cost tracker",
    title: "Every token. Every dollar. Every machine.",
    subtitle: "Tokens, API-equivalent value, real spend and live plan limits for Claude Code, Codex, Cursor and 100+ AI tools.",
  });
}
