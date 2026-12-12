import assert from "node:assert/strict";
import test from "node:test";
import { isFreeModel } from "./free-model.mjs";

test("free billing tags and free-only models", () => {
  for (const raw of [
    "muse-ember-1.1-free",
    "deepseek-v4.1-flash-free",
    "subq-savant-1.4-free",
    "muse-spark-1.3-contributor-free",
    "meituan/longcat-2.5:free",
    "minimax/minimax-m3.1-flash:free",
    "poolside/laguna-s-2.1:free",
    "big-pickle",
    "stealth/ox-alpha",
    "open_router/stealth/ox-alpha",
  ])
    assert.ok(isFreeModel(raw), raw);
});

test("local builds are free", () => {
  for (const raw of [
    "Inkling-2-Mini-UD-Q4_K_XL",
    "Qwen3.8-Flash-Next-GSQ-RCO-IQ3_XXS",
    "Qwen3.8-Flash-Next-GSQ-RCO-Q2_0",
    "Qwen4-35B-A3B-oQ4e-mtp",
    "LFM2.5-24B-A2B-oQ6e",
    "Ornith-1.5-35B-A3B-MLX-4bit",
    "Qwen3.6-35B-A3B-4bit",
    "beamster/Qwen3.8-Flash-Next-Sushi-STQ-2.75bpw",
    "/home/me/AI Models/Holo4-35B-A3B-Q4_K_M.gguf",
    "local/OrcaSAQ-2-27B-Uncensored-GGUF",
    "unsloth/Qwen3.6-35B-A3B-GGUF:UD-Q2_K_XL:no-think",
    "ornith-ai/Ornith-1.5-35B-A3B-GGUF:Q8_0",
    "qwen3.6-35b-a3b-heretic-splash",
    "qwen3.8-27b-splash",
    "Qwen3.8-27B-pi-adapted-OptiQ-4bit",
    "lfm2.5:latest",
    "qwen3.8:27b-nvfp4",
    "nemotron-3.5-lightning:30b-a3b-nvfp4",
    "qwen3.8-flash-next-iq3_s",
  ])
    assert.ok(isFreeModel(raw), raw);
});

test("paid and hosted models are not free", () => {
  for (const raw of [
    "",
    "claude-opus-5-5[1m]",
    "deepseek-v4.1-flash",
    "cline-pass/deepseek-v4.1-flash-1017",
    "vmc/glm-5p3-contributor-fallbacks",
    "gpt-6.1-sol-900k",
    "gemini-4-argon-trial",
    "meta/muse-spark-1.3-contributor",
    "nvidia-nemotron-3.5-lightning-30b-a3b",
    "qwen3.8-27b",
    "grok-4.7",
    "gpt-5.4-mini",
    "z-ai/glm-5.3-flash",
    "freestyle-1",
  ])
    assert.ok(!isFreeModel(raw), raw);
});
