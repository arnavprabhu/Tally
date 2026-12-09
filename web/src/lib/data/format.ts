// Pure formatting helpers — safe for server and client components.

export function fmtUsd(n: number | null | undefined, opts: { compact?: boolean } = {}): string {
  if (n == null || !Number.isFinite(n)) return "—";
  const abs = Math.abs(n);
  if (opts.compact && abs >= 10_000) {
    return (
      "$" +
      new Intl.NumberFormat("en-US", { notation: "compact", maximumFractionDigits: 1 }).format(n)
    );
  }
  const digits = abs > 0 && abs < 1 ? (abs < 0.01 ? 4 : 3) : 2;
  return new Intl.NumberFormat("en-US", {
    style: "currency",
    currency: "USD",
    minimumFractionDigits: abs >= 1000 ? 0 : 2,
    maximumFractionDigits: abs >= 1000 ? 0 : digits,
  }).format(n);
}

export function fmtTokens(n: number | null | undefined): string {
  if (n == null || !Number.isFinite(n)) return "—";
  const abs = Math.abs(n);
  if (abs >= 1e12) return (n / 1e12).toFixed(2) + "T";
  if (abs >= 1e9) return (n / 1e9).toFixed(abs >= 1e11 ? 0 : abs >= 1e10 ? 1 : 2) + "B";
  if (abs >= 1e6) return (n / 1e6).toFixed(abs >= 1e8 ? 0 : abs >= 1e7 ? 1 : 2) + "M";
  if (abs >= 1e3) return (n / 1e3).toFixed(abs >= 1e5 ? 0 : 1) + "K";
  return String(Math.round(n));
}

export function fmtInt(n: number | null | undefined): string {
  if (n == null || !Number.isFinite(n)) return "—";
  return new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 }).format(n);
}

export function fmtPct(n: number | null | undefined, digits = 0): string {
  if (n == null || !Number.isFinite(n)) return "—";
  return n.toFixed(digits) + "%";
}

export function fmtMultiplier(n: number | null | undefined): string {
  if (n == null || !Number.isFinite(n)) return "—";
  if (n >= 100) return Math.round(n) + "×";
  if (n >= 10) return n.toFixed(1) + "×";
  return n.toFixed(2) + "×";
}

export function fmtRelative(date: Date | string | null | undefined, now: number): string {
  if (!date) return "never";
  const t = typeof date === "string" ? Date.parse(date) : date.getTime();
  const s = Math.round((now - t) / 1000);
  const future = s < 0;
  const a = Math.abs(s);
  let out: string;
  if (a < 45) out = `${a}s`;
  else if (a < 3600) out = `${Math.round(a / 60)}m`;
  else if (a < 86400) out = `${Math.round(a / 3600)}h`;
  else if (a < 86400 * 45) out = `${Math.round(a / 86400)}d`;
  else out = `${Math.round(a / (86400 * 30))}mo`;
  return future ? `in ${out}` : `${out} ago`;
}

export function fmtDuration(ms: number): string {
  if (ms <= 0) return "0S";
  const s = Math.floor(ms / 1000);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  const p = (x: number) => String(x).padStart(2, "0");
  if (d > 0) return `${d}D ${p(h)}H ${p(m)}M`;
  if (h > 0) return `${h}H ${p(m)}M ${p(sec)}S`;
  return `${m}M ${p(sec)}S`;
}

export function fmtDateTime(date: Date | string | null | undefined, tz: string): string {
  if (!date) return "—";
  const d = typeof date === "string" ? new Date(date) : date;
  return new Intl.DateTimeFormat("en-US", {
    timeZone: tz,
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(d);
}

export function fmtDate(date: Date | string | null | undefined, tz: string): string {
  if (!date) return "—";
  const d = typeof date === "string" ? new Date(date) : date;
  return new Intl.DateTimeFormat("en-US", {
    timeZone: tz,
    year: "numeric",
    month: "short",
    day: "2-digit",
  }).format(d);
}

const PROVIDER_NAMES: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  cursor: "Grok Build",
  gemini: "Gemini",
  openrouter: "OpenRouter",
  openai: "OpenAI",
  anthropic: "Anthropic",
  copilot: "Copilot",
  zai: "z.ai",
  kimi: "Kimi",
  kiro: "Kiro",
  factory: "Factory",
  amp: "Amp",
  opencode: "OpenCode",
  opencodego: "OpenCode Go",
  clinepass: "ClinePass",
  hermes: "Hermes Agent",
  pi: "Pi",
  uraioncode: "UraionCode",
  vertexai: "Vertex AI",
  bedrock: "Bedrock",
  mistral: "Mistral",
  deepseek: "DeepSeek",
  groq: "Groq",
  xai: "xAI",
  perplexity: "Perplexity",
  ollama: "Ollama",
  jetbrains: "JetBrains AI",
  augment: "Augment",
  windsurf: "Windsurf",
  minimax: "MiniMax",
};

export function providerName(id: string): string {
  return PROVIDER_NAMES[id] ?? (id ? id.charAt(0).toUpperCase() + id.slice(1) : "Unknown");
}

export function osName(os: string): string {
  if (os === "darwin") return "macOS";
  if (os === "linux") return "Linux";
  if (os === "windows") return "Windows";
  return os || "—";
}
