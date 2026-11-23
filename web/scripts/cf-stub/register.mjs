// Node loader hook for tests/scripts: resolves `cloudflare:workers` to a stub whose `env`
// is filled by scripts/d1-local.mts (a Miniflare-backed local D1 binding).
import { register } from "node:module";
register(new URL("./hooks.mjs", import.meta.url));
