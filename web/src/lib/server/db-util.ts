// Raw SQL on D1. Drizzle builds the SQL; it runs directly on the D1 binding so a group of
// statements can go out as one D1 batch (one round trip, executed as a single transaction).
import type { SQL } from "drizzle-orm";
import { SQLiteAsyncDialect } from "drizzle-orm/sqlite-core";
import { d1 } from "@/db";

const dialect = new SQLiteAsyncDialect();

/** D1 binds null, numbers, strings and ArrayBuffers; normalize the rest. */
function param(v: unknown): unknown {
  if (v === undefined) return null;
  if (typeof v === "boolean") return v ? 1 : 0;
  if (v instanceof Date) return v.getTime();
  if (typeof v === "bigint") return Number(v);
  return v;
}

export function prepare(q: SQL): D1PreparedStatement {
  const { sql, params } = dialect.sqlToQuery(q);
  return d1().prepare(sql).bind(...params.map(param));
}

/** Run raw SQL and return rows. */
export async function queryRows<T = Record<string, unknown>>(q: SQL): Promise<T[]> {
  const res = await prepare(q).all<T>();
  return res.results ?? [];
}

/** Run a raw SQL statement; returns the number of rows it changed. */
export async function execute(q: SQL): Promise<number> {
  const res = await prepare(q).run();
  return res.meta?.changes ?? 0;
}

/** Run statements as one D1 batch (sequential, all-or-nothing); returns each statement's rows. */
export async function batch<T = Record<string, unknown>>(qs: SQL[]): Promise<T[][]> {
  if (!qs.length) return [];
  const res = await d1().batch<T>(qs.map(prepare));
  return res.map((r) => r.results ?? []);
}

export function num(v: unknown): number {
  if (v === null || v === undefined) return 0;
  const n = typeof v === "number" ? v : Number(v);
  return Number.isFinite(n) ? n : 0;
}

export function numOrNull(v: unknown): number | null {
  if (v === null || v === undefined) return null;
  const n = typeof v === "number" ? v : Number(v);
  return Number.isFinite(n) ? n : null;
}

/** Date from a raw-SQL timestamp: epoch ms (D1 INTEGER columns), Date, or a date string. */
export function toDate(v: unknown): Date | null {
  if (v === null || v === undefined) return null;
  if (v instanceof Date) return v;
  const d = typeof v === "number" ? new Date(v) : /^\d+$/.test(String(v)) ? new Date(Number(v)) : new Date(String(v));
  return Number.isNaN(d.getTime()) ? null : d;
}

/** SQLite boolean (0/1/null) → boolean. */
export function bool(v: unknown): boolean {
  return v === true || v === 1 || v === "1";
}
