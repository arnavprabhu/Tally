// RFC 4180 CSV formatting with spreadsheet formula-injection protection (pure, no deps).

const NUMERIC = /^-?\d+(\.\d+)?$/;
// Formula triggers (OWASP): = + - @ and tab/CR/LF. Spreadsheets skip leading whitespace
// before evaluating, so " =cmd" / "\n=cmd" are formulas too.
const FORMULA = /^[\s\u00a0\ufeff]*[=+\-@]|^[\t\r\n]/;

/** RFC 4180 cell; text cells that a spreadsheet would treat as a formula are prefixed with '. */
export function csvCell(v: unknown): string {
  if (v === null || v === undefined) return "";
  if (typeof v === "number") return Number.isFinite(v) ? String(v) : "";
  let s = v instanceof Date ? v.toISOString() : String(v);
  if (FORMULA.test(s) && !NUMERIC.test(s)) s = `'${s}`;
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

export function toCsv(header: readonly string[], rows: unknown[][]): string {
  const lines = [header.map(csvCell).join(",")];
  for (const r of rows) lines.push(r.map(csvCell).join(","));
  return lines.join("\r\n") + "\r\n";
}
