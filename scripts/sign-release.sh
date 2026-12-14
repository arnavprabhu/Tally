#!/bin/sh
# Sign the agent release for the agent source staged in git (what is about to be
# committed). Builds every platform reproducibly from a clean export of the index,
# hashes the binaries and signs the manifest with the maintainer's offline key,
# writing agent/release/release.txt{,.sig}. The server rebuilds the same source and
# only publishes the manifest when its binaries match it byte for byte, so the
# signing key never has to exist on a build host or in CI.
#
#   scripts/sign-release.sh              # sign the staged agent source (pre-commit hook)
#   scripts/sign-release.sh --worktree   # sign the working tree instead
#
# Key: $TALLY_RELEASE_KEY or ~/.config/tally-release/signing.key (keep a backup —
# without it installed agents can't be updated until they're reinstalled by hand).
set -eu
root=$(git rev-parse --show-toplevel)
key="${TALLY_RELEASE_KEY:-$HOME/.config/tally-release/signing.key}"
if [ ! -f "$key" ]; then
  echo "sign-release: no signing key at $key" >&2
  exit 1
fi
tmp=$(mktemp -d "${TMPDIR:-/tmp}/tally-sign.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

if [ "${1:-}" = "--worktree" ]; then
  src="$root"
else
  git -C "$root" ls-files -z -- agent | git -C "$root" checkout-index -z --stdin --prefix="$tmp/src/"
  src="$tmp/src"
fi
# The staged source is built from a bare export, which has no private deploy file or
# web/.env.local next to it: resolve the default server from the real checkout.
TALLY_DEFAULT_SERVER=$(sh "$root/scripts/default-server.sh")
export TALLY_DEFAULT_SERVER
OUT="$tmp/out" SIGN_KEY="$key" RELEASE_DIR="$root/agent/release" sh "$src/agent/scripts/build-release.sh" >"$tmp/log" 2>&1 || {
  cat "$tmp/log" >&2
  exit 1
}
grep -E '^(tally |signed release)' "$tmp/log" || true
