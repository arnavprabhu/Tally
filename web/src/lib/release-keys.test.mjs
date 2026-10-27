// node --test src/lib/release-keys.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createPublicKey, verify } from "node:crypto";
import { fileURLToPath } from "node:url";
import { RELEASE_KEY_RE, RELEASE_PUBLIC_KEYS, releaseKeyPem } from "./release-keys.ts";

const root = fileURLToPath(new URL("../../../", import.meta.url));

test("web release keys equal the keys compiled into the agent", () => {
  const go = readFileSync(`${root}agent/internal/release/release.go`, "utf8");
  const block = go.match(/var PublicKeys = \[\]string\{([\s\S]*?)\}/);
  assert.ok(block, "PublicKeys block not found in release.go");
  const goKeys = [...block[1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
  assert.deepEqual([...RELEASE_PUBLIC_KEYS], goKeys);
  for (const k of RELEASE_PUBLIC_KEYS) assert.match(k, RELEASE_KEY_RE);
});

test("the committed signed manifest verifies with the published key", () => {
  const manifest = readFileSync(`${root}agent/release/release.txt`);
  const sig = Buffer.from(readFileSync(`${root}agent/release/release.txt.sig`, "utf8").trim(), "base64");
  const ok = RELEASE_PUBLIC_KEYS.some((k) => verify(null, manifest, createPublicKey(releaseKeyPem(k)), sig));
  assert.ok(ok);
});
