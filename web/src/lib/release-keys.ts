// Public ed25519 keys that sign agent release manifests (release.txt). Must equal
// `PublicKeys` in agent/internal/release/release.go; release-keys.test.mjs checks that.
// The installer verifies against these, and /docs publishes them so a user can verify
// a release independently of this server.
export const RELEASE_PUBLIC_KEYS: readonly string[] = ["QHsUzRuQTjns7fMgR7OP50pdkaf4ofl4afT0tg1axP8="];

/** A raw 32-byte ed25519 key in base64 is exactly 43 chars + "=". */
export const RELEASE_KEY_RE = /^[A-Za-z0-9+/]{43}=$/;

/** SPKI PEM for a raw base64 ed25519 key (the 12-byte DER prefix is base64-aligned). */
export function releaseKeyPem(key: string): string {
  return `-----BEGIN PUBLIC KEY-----\nMCowBQYDK2VwAyEA${key}\n-----END PUBLIC KEY-----`;
}
