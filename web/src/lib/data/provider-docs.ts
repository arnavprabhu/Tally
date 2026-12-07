import { readdir, readFile } from "node:fs/promises";
import path from "node:path";

export type ProviderDoc = {
  id: string;
  name: string;
  kind: string;
  summary: string;
  status: string;
  group: string;
  /** Public, cleaned "where the data comes from" text (may be empty). */
  source: string;
  /** Public, cleaned setup instructions (may be empty). */
  setup: string;
  /** What Tally can report for this provider. */
  tracks: { tokens: boolean; limits: boolean; credits: boolean; spend: boolean };
};

type Tracks = ProviderDoc["tracks"];

const STATIC_RAW: Omit<ProviderDoc, "source" | "setup" | "tracks">[] = [
  { id: "claude", name: "Claude Code", kind: "Local logs · Local login", summary: "Session logs under ~/.claude; 5-hour and weekly windows.", status: "", group: "Coding agents" },
  { id: "codex", name: "Codex", kind: "Local logs · Local login", summary: "Rollout logs under ~/.codex; primary/secondary rate-limit windows.", status: "", group: "Coding agents" },
  { id: "cursor", name: "Cursor", kind: "Local login", summary: "Monthly request quota and usage-based spend.", status: "", group: "IDEs & coding subscriptions" },
  { id: "gemini", name: "Gemini CLI", kind: "Local logs · Local login", summary: "Chat logs under ~/.gemini plus daily quota.", status: "", group: "Coding agents" },
  { id: "copilot", name: "GitHub Copilot", kind: "Local login", summary: "Premium request quota.", status: "", group: "IDEs & coding subscriptions" },
  { id: "openrouter", name: "OpenRouter", kind: "API key", summary: "Credits balance and billed usage.", status: "", group: "LLM APIs & cloud platforms" },
  { id: "openai", name: "OpenAI API", kind: "API key", summary: "Billed costs and token usage by model.", status: "", group: "LLM APIs & cloud platforms" },
  { id: "anthropic", name: "Anthropic API", kind: "API key", summary: "Billed costs and token usage by model.", status: "", group: "LLM APIs & cloud platforms" },
];

const STATIC: ProviderDoc[] = STATIC_RAW.map((p) => ({ ...p, source: p.summary, setup: "", tracks: tracksOf(p.kind, p.summary, "") }));

/** Hermes Agent is documented in prose (hermes.md), not in a provider table. */
const HERMES: ProviderDoc = {
  id: "hermes",
  name: "Hermes Agent",
  kind: "Local logs",
  summary: "Per-model usage from every Hermes home's session store, including subagents, cron and gateway runs.",
  status: "implemented",
  group: "Coding agents",
  source:
    "Each Hermes home (~/.hermes, $HERMES_HOME and every profile) keeps a state.db session store. Tally opens it read-only and reads only numeric usage columns plus the project folder: API calls, input, output, cache read/write and reasoning tokens, and the estimated or actual cost Hermes recorded per session, model and billing route. Message content is never read.",
  setup: "Nothing. Tally finds every Hermes home and profile automatically.",
  tracks: { tokens: true, limits: false, credits: false, spend: true },
};

/** Friendly public group names, in display order. */
const GROUPS: [RegExp, string][] = [
  [/^cli coding-agent/i, "Coding agents"],
  [/^ide/i, "IDEs & coding subscriptions"],
  [/^(anthropic|openai|llm api)/i, "LLM APIs & cloud platforms"],
  [/^ai apis|gateway/i, "AI APIs, gateways & services"],
];
export const GROUP_ORDER = [...new Set(GROUPS.map(([, g]) => g))];

// The agent docs file a provider by vendor; the public site groups by what the tool is.
const GROUP_OVERRIDES: Record<string, string> = {
  claude: "Coding agents",
  codex: "Coding agents",
  opencode: "Coding agents", // harness, not a model provider
  opencodego: "IDEs & coding subscriptions", // provider subscription
};

function groupLabel(raw: string): string {
  for (const [re, label] of GROUPS) if (re.test(raw)) return label;
  return raw;
}

const KIND_LABEL: Record<string, string> = {
  local_logs: "Local logs",
  local_auth: "Local login",
  api_key: "API key",
};

function clean(s: string): string {
  return s
    .replace(/<br\s*\/?>/gi, " ")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/[`*]/g, "")
    .replace(/\\\|/g, "|")
    .replace(/\s+/g, " ")
    .trim();
}

// Internal engineering notes that belong in the repo docs, not on the public site.
const INTERNAL = /codexbar|this mac|this machine|installed here|fixtures?\b|untested|not ported|realcheck|verified live|references\//i;

/** Cleaned text with internal-note sentences removed. */
function publicText(raw: string): string {
  const text = clean(raw);
  if (!text || text === "—" || text === "-") return "";
  return text
    .split(/(?<=[.;])\s+(?=[A-Z0-9(])/)
    .filter((s) => !INTERNAL.test(s))
    .join(" ")
    .trim();
}

function tracksOf(kind: string, source: string, billing: string): Tracks {
  const k = kind.toLowerCase();
  const s = source.toLowerCase();
  return {
    tokens:
      k.includes("local logs") ||
      /\btokens\b|token usage|token counts|per-model|input\/output|cache read|cache-hit|token_count|tokenusage/.test(s),
    limits: /\b(5h|5-hour|weekly|monthly|window|windows|quota|quotas|rate.limits?|limits?|spend cap|daily_\w+|daily free)\b/.test(s),
    credits: /credit|balance|prepaid|top.?up/.test(s),
    spend: /cost|billing|billed|spend|invoice|usd|\$/.test(s) || billing === "api",
  };
}

// Facts the table columns don't capture (documented in the row's status notes).
const TRACK_OVERRIDES: Record<string, Partial<Tracks>> = {
  grok: { tokens: true, limits: true },
  claudeplatform: { tokens: true },
  // Token quotas, not token usage events.
  xkiro: { tokens: false },
  chatbox: { tokens: false },
};

function cells(line: string): string[] {
  // split on unescaped pipes
  const out: string[] = [];
  let cur = "";
  for (let i = 0; i < line.length; i++) {
    const c = line[i];
    if (c === "\\" && line[i + 1] === "|") {
      cur += "\\|";
      i++;
    } else if (c === "|") {
      out.push(cur);
      cur = "";
    } else cur += c;
  }
  out.push(cur);
  return out.slice(1, -1).map((x) => x.trim());
}

function kindOf(raw: string, hasCredentialCol: boolean): string {
  const parts = clean(raw)
    .split(/[,\s]+/)
    .map((p) => KIND_LABEL[p.toLowerCase()])
    .filter(Boolean);
  if (parts.length) return [...new Set(parts)].join(" · ");
  return hasCredentialCol ? "API key" : "—";
}

const STATUS_WORD = /^(implemented|partial|stub|planned|experimental|untested|beta|detect-only|limits-only|manual-credential)/;

function statusOf(raw: string): string {
  const plain = clean(raw).toLowerCase();
  const lead = plain.match(STATUS_WORD);
  if (lead) return lead[1];
  const m = raw.match(/\*\*([^*]+)\*\*/);
  const s = clean(m ? m[1] : raw).toLowerCase();
  const word = s.match(STATUS_WORD);
  return word ? word[1] : (s.split(/[ (.,;:]/)[0] ?? "").slice(0, 24);
}

/** Setup text for tables that list credentials instead of a setup column. */
function credentialSetup(id: string, cred: string, status: string): string {
  const c = publicText(cred);
  const manual = clean(status).match(/manual-credential:?\s*(.*)$/i)?.[1]?.trim();
  if (!c || /^—/.test(c)) {
    return manual ? `Paste the credential with tally keys set ${id} (${manual}).` : `Run tally keys set ${id}.`;
  }
  return `Run tally keys set ${id} and paste the credential, or set it in the environment: ${c}.`;
}

/** Parse provider tables (`| id | name | … |`) out of one markdown file. */
export function parseProviderMarkdown(text: string, fallbackGroup: string): ProviderDoc[] {
  const group = groupLabel(clean(text.match(/^#\s+(.+)$/m)?.[1] ?? fallbackGroup).replace(/\s*\(.*\)\s*$/, ""));
  const lines = text.split("\n");
  const out: ProviderDoc[] = [];
  for (let i = 0; i < lines.length; i++) {
    const head = lines[i].trim();
    if (!head.startsWith("|")) continue;
    const h = cells(head).map((c) => clean(c).toLowerCase());
    const idIdx = h.findIndex((c) => c === "id" || c === "provider id");
    const nameIdx = h.findIndex((c) => c === "name");
    if (idIdx === -1 || nameIdx === -1) continue;
    const kindIdx = h.findIndex((c) => c === "kind");
    const srcIdx = h.findIndex((c) => c.startsWith("data source"));
    const statusIdx = h.findIndex((c) => c === "status");
    const credIdx = h.findIndex((c) => c.startsWith("credential"));
    const setupIdx = h.findIndex((c) => c === "setup" || c === "user setup");
    const billingIdx = h.findIndex((c) => c === "billing");
    let j = i + 1;
    if (lines[j]?.trim().startsWith("|---") || /^\|\s*:?-/.test(lines[j]?.trim() ?? "")) j++;
    for (; j < lines.length && lines[j].trim().startsWith("|"); j++) {
      const r = cells(lines[j].trim());
      const id = clean(r[idIdx] ?? "").split(/[\s/,]+/)[0];
      if (!id || !/^[a-z0-9][a-z0-9_.-]*$/i.test(id)) continue;
      const kind = kindIdx >= 0 ? kindOf(r[kindIdx] ?? "", credIdx >= 0) : credIdx >= 0 ? "API key" : "—";
      const rawSource = srcIdx >= 0 ? r[srcIdx] ?? "" : "";
      const rawStatus = statusIdx >= 0 ? r[statusIdx] ?? "" : "";
      const source = publicText(rawSource);
      out.push({
        id,
        name: clean(r[nameIdx] ?? id),
        kind,
        summary: source.slice(0, 150),
        status: statusIdx >= 0 ? statusOf(rawStatus) : "",
        group: GROUP_OVERRIDES[id] ?? group,
        source,
        setup:
          setupIdx >= 0
            ? publicText(r[setupIdx] ?? "")
            : credIdx >= 0
              ? credentialSetup(id, r[credIdx] ?? "", rawStatus)
              : "",
        tracks: {
          ...tracksOf(kind, clean(rawSource), billingIdx >= 0 ? clean(r[billingIdx] ?? "").toLowerCase() : ""),
          ...TRACK_OVERRIDES[id],
        },
      });
    }
    i = j - 1;
  }
  return out;
}

function titleCase(id: string) {
  return id.charAt(0).toUpperCase() + id.slice(1);
}

function sortByGroup(list: ProviderDoc[]): ProviderDoc[] {
  const rank = (g: string) => {
    const i = GROUP_ORDER.indexOf(g);
    return i === -1 ? GROUP_ORDER.length : i;
  };
  // Stable sort keeps the docs' own order inside each group.
  return [...list].sort((a, b) => rank(a.group) - rank(b.group));
}

/** Built at prerender time from agent/docs/providers/*.md (falls back to provider dirs, then a static list). */
export async function getProviderDocs(): Promise<{ source: "docs" | "agent" | "static"; providers: ProviderDoc[] }> {
  "use cache";
  const root = path.join(process.cwd(), "..", "agent");
  try {
    const dir = path.join(root, "docs", "providers");
    const files = (await readdir(dir)).filter((f) => f.endsWith(".md")).sort();
    const seen = new Set<string>();
    const providers: ProviderDoc[] = [];
    for (const f of files) {
      const text = await readFile(path.join(dir, f), "utf8");
      for (const p of parseProviderMarkdown(text, titleCase(f.replace(/\.md$/, "")))) {
        if (seen.has(p.id)) continue;
        seen.add(p.id);
        providers.push(p);
      }
    }
    if (providers.length) {
      // Claude Code and Hermes Agent are documented outside the group tables.
      if (!seen.has("claude")) providers.unshift(STATIC[0]);
      if (!seen.has("hermes")) providers.push(HERMES);
      return { source: "docs", providers: sortByGroup(providers) };
    }
  } catch {
    /* no docs dir */
  }
  try {
    const dir = path.join(root, "internal", "providers");
    const entries = await readdir(dir, { withFileTypes: true });
    const skip = new Set(["all", "cliagentkit", "apikit", "gatewaykit", "idekit"]);
    const ids = entries
      .filter((e) => e.isDirectory() && !skip.has(e.name) && !e.name.endsWith("kit"))
      .map((e) => e.name)
      .sort();
    if (ids.length) {
      const known = new Map([...STATIC, HERMES].map((p) => [p.id, p]));
      return {
        source: "agent",
        providers: sortByGroup(
          ids.map(
            (id) =>
              known.get(id) ?? {
                id,
                name: titleCase(id),
                kind: "—",
                summary: "",
                status: "",
                group: "Providers",
                source: "",
                setup: "",
                tracks: { tokens: false, limits: false, credits: false, spend: false },
              },
          ),
        ),
      };
    }
  } catch {
    /* not in a monorepo checkout (e.g. deployed) */
  }
  return { source: "static", providers: sortByGroup([...STATIC, HERMES]) };
}

export async function getProviderDoc(id: string): Promise<ProviderDoc | undefined> {
  const { providers } = await getProviderDocs();
  return providers.find((p) => p.id === id);
}
