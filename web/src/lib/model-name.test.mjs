import assert from "node:assert/strict";
import test from "node:test";
import { canonicalModel } from "./model-name.mjs";

test("routes, deployment tags and fallbacks collapse", () => {
  const same = [
    "cline-pass/deepseek-v4.1-flash-1017",
    "deepseek/deepseek-v4.1-flash-1017",
    "deepseek-v4.1-flash",
    "vmc/cw-deepseek-v41-flash-1017-fallbacks",
    "vmc/deepseek-v4p1-flash-contributor-fallbacks",
    "deepseek-v4.1-flash-free",
  ];
  for (const raw of same) assert.equal(canonicalModel(raw), "deepseek-v4.1-flash", raw);
});

test("router codenames and version spellings", () => {
  assert.equal(canonicalModel("vmc/glm-5p3-contributor-fallbacks"), "glm-5.3");
  assert.equal(canonicalModel("vmc/cw-glm-53-flash-fallbacks"), "glm-5.3-flash");
  assert.equal(canonicalModel("vmc/k3-contributor-fallbacks"), "kimi-k3");
  assert.equal(canonicalModel("moonshotai/kimi-k3.1-pro"), "kimi-k3.1-pro");
});

test("the contributor tag is dropped", () => {
  for (const raw of ["muse-spark-1.3", "muse-spark-1.3-contributor", "opencode-go/muse-spark-1.3-contributor", "muse-spark-1.3-contributor-fallbacks"]) {
    assert.equal(canonicalModel(raw), "muse-spark-1.3", raw);
  }
  assert.equal(canonicalModel("muse-spark-1.2-contributor"), "muse-spark-1.2");
  assert.equal(canonicalModel("gpt-6.1-sol-contributor-high"), "gpt-6.1-sol");
  // Only as a trailing tag: a name that merely contains the word is left alone.
  assert.equal(canonicalModel("contributor-7b"), "contributor-7b");
});

test("context-window tags collapse", () => {
  assert.equal(canonicalModel("claude-opus-5-5[1m]"), "claude-opus-5-5");
  assert.equal(canonicalModel("claude-opus-5-5 (1m)"), "claude-opus-5-5");
  assert.equal(canonicalModel("claude-opus-5-5[200k]"), "claude-opus-5-5");
});

test("reasoning-effort tags collapse", () => {
  for (const raw of ["grok-4.7", "grok-4.7-high", "grok-4.7-medium", "grok-4.7-low", "grok-4.7-medium-fast"]) {
    assert.equal(canonicalModel(raw), "grok-4.7", raw);
  }
  assert.equal(canonicalModel("claude-opus-5-5-high"), "claude-opus-5-5");
});

test("confirmed tag variants collapse", () => {
  const groups = [
    ["gemini-4-argon", "gemini-4-argon-trial"],
    ["claude-opus-4-6", "claude-opus-4-6-thinking"],
    ["claude-sonnet-5-5", "claude-sonnet-5-5-xhigh"],
    ["gpt-6.1-sol", "gpt-6.1-sol-900k"],
    ["gemini-3.1-pro", "gemini-3.1-pro-preview"],
    ["gemini-3.8-flash", "gemini-3.8-flash-control"],
    ["gemini-3-flash", "gemini-3-flash-a", "gemini-3-flash-preview"],
    ["grok-4.6", "grok-4.6-build"],
    ["grok-4.7", "grok-4.7-build"],
  ];
  for (const [want, ...raws] of groups) {
    for (const raw of raws) assert.equal(canonicalModel(raw), want, raw);
  }
});

test("local quantisation and build tags collapse", () => {
  const groups = [
    ["qwen3.6-35b-a3b", "qwen3.6-35b-a3b-4bit", "qwen3.6-35b-a3b-gguf:ud-q2_k_xl", "qwen3.6-35b-a3b-gguf:ud-q2_k_xl:no-think", "qwen3.6-35b-a3b-heretic-splash", "qwen3.6:35b-a3b-nvfp4", "qwen3.6-35b-a3b-ud-q4_k_m", "qwen3.6-35b-a3b-ud-q4_k_xl", "qwen35b"],
    ["qwen3.8-27b", "qwen3.8-27b-4bit", "qwen3.8-27b-gguf:ud-q8_k_l", "qwen3.8:27b-nvfp4", "qwen3.8-27b-oq4e-mtp", "qwen3.8-27b-pi-adapted-optiq-4bit", "qwen3.8-27b-splash", "qwen3.8-27b-ud-q4_k_xl", "swift-1.5-qwen3.8-27b-gsq-rco"],
    ["ornith-1.5-35b-a3b", "ornith-1.5-35b", "ornith-1.5-35b-a3b-gguf:q8_0", "ornith-1.5-35b-a3b-mlx-4bit", "ornith-1.5-35b-a3b-optiq-4bit", "ornith-1.5-35b-a3b-oq6e-mtp"],
    ["inkling-2-mini", "inkling-2-mini-oq4e-mtp", "inkling-2-mini-ud-q4_k_xl"],
    ["nemotron-3.5-lightning", "nemotron-3.5-lightning:30b-a3b-nvfp4", "nvidia-nemotron-3.5-lightning-30b-a3b"],
    ["uraion-cyber-v1", "uraion-cyber-v1.0-q4_k_xl"],
  ];
  for (const [want, ...raws] of groups) {
    for (const raw of raws) assert.equal(canonicalModel(raw), want, raw);
  }
});

test("different local models stay distinct", () => {
  assert.notEqual(canonicalModel("qwen3.6-35b-a3b-4bit"), canonicalModel("qwen3.8-27b-4bit"));
  assert.notEqual(canonicalModel("qwen3.8-27b"), canonicalModel("qwen3.8-flash-next"));
  assert.notEqual(canonicalModel("orcasaq-2-27b-uncensored-gguf"), canonicalModel("holo4-35b-a3b-q4_k_m.gguf"));
});
