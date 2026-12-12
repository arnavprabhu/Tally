// Free usage, read from the raw model name an agent reported.
//
// canonicalModel() merges "deepseek-v4.1-flash-free" with the paid "deepseek-v4.1-flash"
// and a local "Qwen3.8-27B-UD-Q4_K_XL" build with the hosted "qwen3.8-27b", so whether
// a row was free has to be decided on the raw name, at ingest, before the merge.
// A row is free when the name says it is:
//   - a billing tag: "-free" / ":free" (OpenCode Zen, OpenRouter, Kilo free variants);
//   - a model only ever offered free: OpenCode Zen's "big-pickle", OpenRouter "stealth/…";
//   - a model run locally: a file path, GGUF, MLX, a quantisation tag (Q4_K_XL, IQ3_XXS,
//     oQ4e, 4bit, 2.75bpw, nvfp4), a local build tag (GSQ-RCO, Sushi, REAP, splash, …),
//     or an Ollama "name:size" tag.
// Accounts the user marks Free (billing_mode = 'free') are free as well; that is applied
// when the dashboard reads, not here.

const FREE_ONLY = new Set(["big-pickle"]);

const LOCAL = [
  /^(?:\/|~|[a-z]:\\)/, // a file path
  /(?:^|\/)local\//, // "local/OrcaSAQ-2-27B-…"
  /(?:^|[-_.:])gguf(?:$|[-_.:])/,
  /(?:^|[-_:])mlx(?:$|[-_:])/,
  /(?:^|[-_:])(?:ud-)?i?q\d(?:_[a-z0-9]+)*(?=$|[-_:.])/, // q4_k_xl, iq3_xxs, q2_0, q8_0
  /(?:^|[-_:])o?q\d+e(?=$|[-_:])/, // oq4e, oq6e
  /(?:^|[-_:])\d+bit(?=$|[-_:])/, // 4bit
  /(?:^|[-_:])\d+(?:\.\d+)?bpw(?=$|[-_:])/, // 2.75bpw
  /(?:^|[-_:])(?:nvfp4|optiq|gsq-rco|sushi|stq|reap|splash|heretic|pi-adapted|no-think)(?=$|[-_:])/,
  /(?:^|[-_:])o?q\d+e-mtp$/,
  /:(?:latest|\d+(?:\.\d+)?b)(?=$|[-_:])/, // ollama tags: lfm2.5:latest, qwen3.8:27b-nvfp4
];

/** @param {string} raw @returns {boolean} */
export function isFreeModel(raw) {
  const m = String(raw ?? "").trim().toLowerCase();
  if (!m) return false;
  const bare = m.replace(/\[[^\]]*\]$/, "");
  if (/(?:^|[-:])free$/.test(bare)) return true;
  if (/(?:^|\/)stealth\//.test(bare)) return true;
  if (FREE_ONLY.has(bare.slice(bare.lastIndexOf("/") + 1))) return true;
  return LOCAL.some((re) => re.test(bare));
}
