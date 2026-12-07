// Fixed model-family colors. The chart still names every series, so color is a
// recognition aid, not the only cue. Unknown families keep the categorical palette.

export const FAMILY = {
  claude: "#D97757",
  chatgpt: "#3A8BCD",
  google: "#21A366",
  meta: "#0668E1",
  minimax: "#FF6452",
  kimi: "#0B1F3A",
  qwen: "#FF6B00",
  stepfun: "#02F5E7",
  deepseek: "#4D6BFE",
  amazon: "#FFD400",
  grok: "#8B5CF6",
  tencent: "#A8D8FF",
  inkling: "#2F4F4F",
  mistral: "#FF0000",
  nvidia: "#76B900",
} as const;

const RULES: [RegExp, string][] = [
  [/\b(claude|anthropic|opus|sonnet|haiku|fable|mythos)\b/, FAMILY.claude],
  [/\b(gpt|chatgpt|codex|openai)\b|^o[1-9](-|$)/, FAMILY.chatgpt],
  [/\b(gemini|gemma|google|bard)\b/, FAMILY.google],
  [/\b(llama|meta|muse)\b/, FAMILY.meta],
  [/\bminimax\b/, FAMILY.minimax],
  [/\b(kimi|moonshot)\b|^k[23](-|$)/, FAMILY.kimi],
  [/\bqwen/, FAMILY.qwen],
  [/\b(step|stepfun)\b|^step-/, FAMILY.stepfun],
  [/\bdeepseek\b/, FAMILY.deepseek],
  [/\b(amazon|bedrock|titan|nova)\b/, FAMILY.amazon],
  [/\b(grok|xai)\b/, FAMILY.grok],
  [/\b(tencent|hunyuan)\b|^hy[0-9]/, FAMILY.tencent],
  [/\binkling\b/, FAMILY.inkling],
  [/\b(mistral|magistral|codestral|pixtral|devstral)\b/, FAMILY.mistral],
  [/\b(nvidia|nemotron)\b/, FAMILY.nvidia],
];

/** Color for a model id or provider id, or null for the categorical fallback. */
export function modelFamilyColor(value: string): string | null {
  const s = String(value ?? "").toLowerCase();
  if (!s) return null;
  for (const [re, color] of RULES) if (re.test(s)) return color;
  return null;
}
