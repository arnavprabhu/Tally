// Run: node --test src/lib/server/data-helpers.test.mjs   (Node >= 23 strips TS types natively)
import { test } from "node:test";
import assert from "node:assert/strict";
import { daysInRange, localDateKey, localParts, zonedTimeToUtc } from "./time.ts";
import { csvCell, toCsv } from "./csv-format.ts";
import { limitResetKey } from "./alert-keys.ts";
import { isBalanceShape, limitUsedPercent } from "../limit-math.ts";

test("skipped local midnight starts the day at the DST transition", () => {
  for (const [tz, y, m, d, iso] of [
    ["America/Santiago", 2026, 9, 6, "2026-09-06T04:00:00.000Z"],
    ["America/Havana", 2026, 3, 8, "2026-03-08T05:00:00.000Z"],
    ["America/Sao_Paulo", 2018, 11, 4, "2018-11-04T03:00:00.000Z"],
  ]) {
    const t = zonedTimeToUtc(y, m, d, 0, tz);
    assert.equal(t.toISOString(), iso, tz);
    assert.equal(localDateKey(t, tz), `${y}-${String(m).padStart(2, "0")}-${String(d).padStart(2, "0")}`);
    assert.equal(localParts(t, tz).hour, 1);
  }
});

test("ordinary, repeated and offset wall times", () => {
  assert.equal(zonedTimeToUtc(2026, 3, 8, 0, "America/New_York").toISOString(), "2026-03-08T05:00:00.000Z");
  assert.equal(zonedTimeToUtc(2026, 3, 8, 2, "America/New_York").toISOString(), "2026-03-08T07:00:00.000Z");
  assert.equal(zonedTimeToUtc(2026, 11, 1, 1, "America/New_York").toISOString(), "2026-11-01T05:00:00.000Z");
  assert.equal(zonedTimeToUtc(2026, 11, 1, 0, "America/Havana").toISOString(), "2026-11-01T04:00:00.000Z");
  assert.equal(zonedTimeToUtc(2026, 10, 27, 0, "Asia/Kolkata").toISOString(), "2026-10-26T18:30:00.000Z");
  assert.equal(zonedTimeToUtc(2026, 13, 1, 0, "Europe/Berlin").toISOString(), "2026-12-31T23:00:00.000Z");
});

test("daysInRange covers the 3-year CSV export range", () => {
  const from = new Date("2023-10-01T00:00:00Z");
  const to = new Date(from.getTime() + 3 * 366 * 86_400_000);
  const days = daysInRange(from, to, "UTC");
  assert.equal(days.length, 3 * 366);
  assert.equal(days.at(-1).end.getTime(), to.getTime());
});

test("csvCell neutralises formulas behind leading whitespace", () => {
  for (const v of ["=1+1", "+x", "-x", "@x", "\t=x", "\r=x", "\n=x", " =cmd", "  @x", "\u00a0=x"])
    assert.ok(csvCell(v).replace(/^"/, "").startsWith("'"), JSON.stringify(v));
  assert.equal(csvCell("-12.5"), "-12.5");
  assert.equal(csvCell(-3), "-3");
  assert.equal(csvCell("plain"), "plain");
  assert.equal(csvCell("a,b"), '"a,b"');
  assert.equal(csvCell('say "hi"'), '"say ""hi"""');
  assert.equal(csvCell("\n=cmd"), "\"'\n=cmd\"");
  assert.equal(toCsv(["a", "b"], [[1, "x"]]), "a,b\r\n1,x\r\n");
});

test("limit alert key is stable across reset jitter and changes per window", () => {
  const P = "claude:acct:session";
  const k1 = limitResetKey(P, new Date("2026-10-27T10:29:58Z"), "2026-10-27", []);
  assert.equal(k1, `${P}@2026-10-27T10:29:00.000Z`);
  assert.equal(limitResetKey(P, new Date("2026-10-27T10:30:03Z"), "x", [k1]), k1);
  assert.notEqual(limitResetKey(P, new Date("2026-10-27T15:30:00Z"), "x", [k1]), k1);
  const legacy = `${P}@2026-10-27T11:00:00.000Z`; // written by the old round-to-hour scheme
  assert.equal(limitResetKey(P, new Date("2026-10-27T10:45:00Z"), "x", [legacy]), legacy);
  assert.equal(limitResetKey("claude:acct:weekly", new Date("2026-10-27T10:29:58Z"), "x", [k1]), "claude:acct:weekly@2026-10-27T10:29:00.000Z");
  assert.equal(limitResetKey(P, null, "2026-10-27", [k1]), `${P}@2026-10-27`);
});

test("limit percent follows the balance shape, not the unit", () => {
  assert.ok(isBalanceShape({ usedPercent: null, used: null, limit: 12 }));
  assert.equal(limitUsedPercent({ usedPercent: null, used: null, limit: 12 }), null);
  assert.equal(limitUsedPercent({ usedPercent: null, used: 5, limit: 20 }), 25);
  assert.equal(limitUsedPercent({ usedPercent: 42, used: null, limit: null }), 42);
  assert.equal(limitUsedPercent({ usedPercent: null, used: 5, limit: 0 }), null);
});
