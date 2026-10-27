// Run: node --test src/lib/safe-next.test.mjs   (Node >= 23 strips TS types natively)
import { test } from "node:test";
import assert from "node:assert/strict";
import { safeNext } from "./safe-next.ts";

const FALLBACK = "/dashboard";

test("keeps same-origin paths", () => {
  assert.equal(safeNext("/dashboard/alerts"), "/dashboard/alerts");
  assert.equal(safeNext("/device?code=ABCD-EFGH"), "/device?code=ABCD-EFGH");
  assert.equal(safeNext("/a/b?x=1#frag"), "/a/b?x=1#frag");
  assert.equal(safeNext(["/first", "/second"]), "/first");
  assert.equal(safeNext("/a/../b"), "/b");
});

test("rejects off-site and malformed targets", () => {
  const bad = [
    undefined,
    "",
    "dashboard",
    "https://evil.com",
    "javascript:alert(1)",
    "//evil.com",
    "///evil.com",
    "/\\evil.com",
    "\\\\evil.com",
    "/\t/evil.com",
    "/\n/evil.com",
    "/\r/evil.com",
    "\t//evil.com",
    "/ /evil.com",
    "/%2fevil.com",
    "/%2Fevil.com",
    "/%5cevil.com",
    "/%5Cevil.com",
    "//%2fevil.com",
    "/x\u0000y",
    "/x\u2028y",
  ];
  for (const b of bad) assert.equal(safeNext(b), FALLBACK, JSON.stringify(b));
  // Sanity: the original bypass really did resolve off-site.
  assert.equal(new URL("/\t/evil.com", "https://x").origin, "https://evil.com");
});

test("custom fallback", () => {
  assert.equal(safeNext("//evil.com", "/"), "/");
});
