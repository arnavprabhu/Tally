// Canonical model identity used for grouping and labels.
//
// Agents report whatever their tool logged: router paths ("cline-pass/…"),
// deployment tags ("-1017"), fallback aliases ("-contributor-fallbacks"),
// access-tier tags ("-contributor"), billing tags (":free"), vendor prefixes ("moonshotai/…"), and local
// quantisation/build tags (Q4_K_XL, oQ6e, MLX-4bit, …). All of those name the
// same model and must group together.

/** @param {string} raw @returns {string} */
export function canonicalModel(raw) {
  let m = String(raw ?? "").trim().toLowerCase();
  if (!m) return "";

  // Router path prefix: keep the last segment.
  const slash = m.lastIndexOf("/");
  if (slash >= 0) m = m.slice(slash + 1);

  // Billing/availability tags that do not change the model. Context-window tags
  // such as "claude-opus-5-5[1m]" are metadata, not a different model.
  m = m.replace(/\[[^\]]*\]$/, "");
  m = m.replace(/\s*\([^)]*\)$/, "");
  m = m.replace(/:(?:free|latest|beta|preview)$/, "");

  // Routing/deployment suffixes, applied repeatedly (they stack).
  for (;;) {
    const before = m;
    m = m.replace(/-(?:contributor-)?fallbacks$/, "");
    m = m.replace(/-contributor$/, ""); // access-tier tag, e.g. muse-spark-1.3-contributor
    m = m.replace(/-(?:free|latest)$/, "");
    m = m.replace(/-(?:trial|preview|control|build|thinking)$/, "");
    m = m.replace(/-(?:fast|spot|ultrafast|us)$/, "");
    m = m.replace(/-(?:xhigh|high|medium|low|minimal)$/, ""); // reasoning-effort tags
    m = m.replace(/-\d+(?:k|m)(?=-|$)/, ""); // context-window tags such as -900k
    m = m.replace(/-\d{4}(?=-|$)/, ""); // e.g. -1017
    if (m === before) break;
  }

  m = m.replace(/^(?:cw|vmc|or|rtr|nvidia)-/, "");

  // Version spellings: v4p1 / v4-1 → v4.1, glm-5p3 / glm-53 → glm-5.3.
  m = m.replace(/v(\d+)p(\d+)/g, "v$1.$2");
  m = m.replace(/\bdeepseek-v(\d)(\d)\b/g, "deepseek-v$1.$2");
  m = m.replace(/\bglm-(\d+)p(\d+)/g, "glm-$1.$2");
  m = m.replace(/\bglm-(\d)(\d)(?=-|$)/g, "glm-$1.$2");

  // Local builds: strip quantisation and build tags so one local model is one row.
  // Quant suffixes (Q4_K_XL, oQ6e, MLX-4bit, nvfp4, …) and build tags (GSQ-RCO,
  // Sushi, REAP, splash, coder, pi-adapted, …) are not different models.
  m = m.replace(/:/g, "-");
  m = m.replace(/\.gguf$/, "");
  m = m.replace(/-gguf(?=-|$)/, "");
  m = m.replace(/-(?:gsq-rco|sushi|stq|reap)(?:-[\w.]+)*$/, "");
  m = m.replace(/-(?:ud-)?(?:q|iq)\d+(?:_[a-z0-9]+)*/g, "");
  m = m.replace(/-(?:oq|optiq-)?\d+e(?:-mtp)?/g, "");
  m = m.replace(/-(?:mlx-)?(?:\d+bit|bf16|fp16|fp8|fp4|nvfp4)/g, "");
  m = m.replace(/-(?:optiq|splash|heretic-splash|mtp|no-think|coder|pi-adapted)/g, "");
  m = m.replace(/v(\d+)\.0$/, "v$1");

  // Router codenames and local shorthands that are just aliases for a model.
  const aliases = {
    k3: "kimi-k3",
    "gemini-3-flash-a": "gemini-3-flash",
    qwen35b: "qwen3.6-35b-a3b",
    "lfm2.5-24b-a2b": "lfm2.5",
    "nemotron-3.5-lightning-30b-a3b": "nemotron-3.5-lightning",
    "ornith-1.5-35b": "ornith-1.5-35b-a3b",
    "swift-1.5-qwen3.8-27b": "qwen3.8-27b",
    "swift-qwen3.8-flash-next": "qwen3.8-flash-next",
  };
  return aliases[m] ?? m;
}
