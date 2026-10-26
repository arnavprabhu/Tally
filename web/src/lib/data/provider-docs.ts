import { readdir, readFile } from "node:fs/promises";
import path from "node:path";

export type ProviderDoc = {
  id: string;
  name: string;
  kind: string;
  summary: string;
  status: string;
  group: string;
};

const STATIC: ProviderDoc[] = [
  { id: "claude", name: "Claude Code", kind: "Local logs · Local login", summary: "Session logs under ~/.claude; 5-hour and weekly windows.", status: "", group: "Coding agents" },
  { id: "codex", name: "Codex", kind: "Local logs · Local login", summary: "Rollout logs under ~/.codex; primary/secondary rate-limit windows.", status: "", group: "Coding agents" },
  { id: "cursor", name: "Cursor", kind: "Local login", summary: "Monthly request quota and usage-based spend.", status: "", group: "IDEs" },
  { id: "gemini", name: "Gemini CLI", kind: "Local logs · Local login", summary: "Chat logs under ~/.gemini plus daily quota.", status: "", group: "Coding agents" },
  { id: "copilot", name: "GitHub Copilot", kind: "Local login", summary: "Premium request quota.", status: "", group: "IDEs" },
  { id: "openrouter", name: "OpenRouter", kind: "API key", summary: "Credits balance and billed usage.", status: "", group: "APIs" },
  { id: "openai", name: "OpenAI API", kind: "API key", summary: "Billed costs and token usage by model.", status: "", group: "APIs" },
  { id: "anthropic", name: "Anthropic API", kind: "API key", summary: "Billed costs and token usage by model.", status: "", group: "APIs" },
];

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

function statusOf(raw: string): string {
  const m = raw.match(/\*\*([^*]+)\*\*/);
  const s = clean(m ? m[1] : raw).toLowerCase();
  const word = s.match(/^(implemented|partial|stub|planned|experimental|untested|beta|detect-only|limits-only)/);
  return word ? word[1] : (s.split(/[ (.,;:]/)[0] ?? "").slice(0, 24);
}

/** Parse provider tables (`| id | name | … |`) out of one markdown file. */
export function parseProviderMarkdown(text: string, fallbackGroup: string): ProviderDoc[] {
  const group = clean(text.match(/^#\s+(.+)$/m)?.[1] ?? fallbackGroup).replace(/\s*\(.*\)\s*$/, "");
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
    let j = i + 1;
    if (lines[j]?.trim().startsWith("|---") || /^\|\s*:?-/.test(lines[j]?.trim() ?? "")) j++;
    for (; j < lines.length && lines[j].trim().startsWith("|"); j++) {
      const r = cells(lines[j].trim());
      const id = clean(r[idIdx] ?? "").split(/[\s/,]+/)[0];
      if (!id || !/^[a-z0-9][a-z0-9_.-]*$/i.test(id)) continue;
      out.push({
        id,
        name: clean(r[nameIdx] ?? id),
        kind: kindIdx >= 0 ? kindOf(r[kindIdx] ?? "", credIdx >= 0) : credIdx >= 0 ? "API key" : "—",
        summary: srcIdx >= 0 ? clean(r[srcIdx] ?? "").slice(0, 150) : "",
        status: statusIdx >= 0 ? statusOf(r[statusIdx] ?? "") : "",
        group,
      });
    }
    i = j - 1;
  }
  return out;
}

function titleCase(id: string) {
  return id.charAt(0).toUpperCase() + id.slice(1);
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
      // Claude Code is documented separately from the group tables.
      if (!seen.has("claude")) providers.unshift(STATIC[0]);
      return { source: "docs", providers };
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
      const known = new Map(STATIC.map((p) => [p.id, p]));
      return {
        source: "agent",
        providers: ids.map(
          (id) => known.get(id) ?? { id, name: titleCase(id), kind: "—", summary: "", status: "", group: "Providers" },
        ),
      };
    }
  } catch {
    /* not in a monorepo checkout (e.g. deployed) */
  }
  return { source: "static", providers: STATIC };
}
