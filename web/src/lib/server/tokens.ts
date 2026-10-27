import { createHash, randomBytes, randomInt } from "node:crypto";

/** Unambiguous consonants only (no vowels → no words, no 0/O/1/I confusion). */
export const USER_CODE_ALPHABET = "BCDFGHJKLMNPQRSTVWXZ";

export function sha256Hex(s: string): string {
  return createHash("sha256").update(s).digest("hex");
}

export function randomUrlToken(bytes = 32): string {
  return randomBytes(bytes).toString("base64url");
}

/** `tly_` + 43 base64url chars. */
export function generateDeviceToken(): string {
  return "tly_" + randomUrlToken(32);
}

export function generateDeviceCode(): string {
  return randomUrlToken(32);
}

/** `ABCD-EFGH` */
export function generateUserCode(): string {
  let s = "";
  for (let i = 0; i < 8; i++) s += USER_CODE_ALPHABET[randomInt(USER_CODE_ALPHABET.length)];
  return `${s.slice(0, 4)}-${s.slice(4)}`;
}

/** Normalise user input ("abcd efgh", "ABCDEFGH") → "ABCD-EFGH", or null if invalid. */
export function normalizeUserCode(input: string | null | undefined): string | null {
  if (!input) return null;
  const s = input.toUpperCase().replace(/[^A-Z]/g, "");
  if (s.length !== 8) return null;
  for (const ch of s) if (!USER_CODE_ALPHABET.includes(ch)) return null;
  return `${s.slice(0, 4)}-${s.slice(4)}`;
}

/** Device codes are `generateDeviceCode()`: 32 random bytes, base64url (43 chars). */
export function looksLikeDeviceCode(c: string): boolean {
  return /^[A-Za-z0-9_-]{43}$/.test(c);
}

export function looksLikeDeviceToken(t: string): boolean {
  return /^tly_[A-Za-z0-9_-]{43}$/.test(t);
}
