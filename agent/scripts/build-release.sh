#!/bin/sh
# Cross-compile tally for macOS + Linux and publish to web/public/downloads/:
#   tally_<os>_<arch>.tar.gz, checksums.txt (install.sh verifies against it),
#   version.txt (read by pre-0.3 agents' updater), and — only when this build
#   reproduces the signed manifest committed in agent/release/ byte for byte —
#   release.txt + release.txt.sig, the only thing installed agents update from.
#
#   scripts/build-release.sh                       # version from agent/VERSION
#   VERSION=1.2.3 TALLY_DEFAULT_SERVER=https://tally.example.com scripts/build-release.sh
#   SIGN_KEY=~/.config/tally-release/signing.key scripts/build-release.sh   # maintainer: sign
#     (normally via scripts/sign-release.sh / the pre-commit hook, never on the server)
#
# Builds are reproducible: a pinned toolchain (go.mod's go line) with -trimpath,
# -buildvcs=false and fixed GOAMD64/GOARM64 gives identical binaries on any host, which
# is what lets the server rebuild exactly the bytes the maintainer signed.
set -eu
cd "$(dirname "$0")/.."
AGENT_DIR=$(pwd)
VERSION="${VERSION:-$(tr -d ' \n\r' < VERSION)}"
case "$VERSION" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "build-release: VERSION must be MAJOR.MINOR.PATCH, got '$VERSION'" >&2; exit 1 ;;
esac
# Default server baked into the binaries: $TALLY_DEFAULT_SERVER, else what the repo's
# scripts/default-server.sh resolves (private deploy file, then the web app's URL).
SERVER="${TALLY_DEFAULT_SERVER:-}"
if [ -z "$SERVER" ] && [ -f "$AGENT_DIR/../scripts/default-server.sh" ]; then
  SERVER=$(sh "$AGENT_DIR/../scripts/default-server.sh")
fi
SERVER="${SERVER:-http://localhost:3000}"
OUT="${OUT:-$AGENT_DIR/../web/public/downloads}"
RELEASE_DIR="${RELEASE_DIR:-$AGENT_DIR/release}"
TARGETS="${TARGETS:-darwin/arm64 darwin/amd64 linux/amd64 linux/arm64}"

GO_VERSION=$(awk '/^go /{print $2; exit}' go.mod)
GOTOOLCHAIN="go$GO_VERSION"
GOFLAGS=""
GOEXPERIMENT=""
GOAMD64=v1
GOARM64=v8.0
CGO_ENABLED=0
export GOTOOLCHAIN GOFLAGS GOEXPERIMENT GOAMD64 GOARM64 CGO_ENABLED

mkdir -p "$OUT"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/tally-release.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

LDFLAGS="-s -w -X main.version=$VERSION -X main.defaultServer=$SERVER ${EXTRA_LDFLAGS:-}"
echo "tally $VERSION  server=$SERVER  $(go env GOVERSION)"
for t in $TARGETS; do
  os=${t%/*}; arch=${t#*/}
  dir="$WORK/bin/${os}_${arch}"
  mkdir -p "$dir"
  GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false -ldflags "$LDFLAGS" -o "$dir/tally" ./cmd/tally
  cp internal/legal/THIRD_PARTY_NOTICES.txt "$dir/THIRD_PARTY_NOTICES.txt"
  tar -czf "$OUT/tally_${os}_${arch}.tar.gz" -C "$dir" tally THIRD_PARTY_NOTICES.txt
  printf '  %-14s %s\n' "$os/$arch" "$(du -h "$OUT/tally_${os}_${arch}.tar.gz" | cut -f1)"
done

# Release manifest: sha256 of each binary (not the tarball — tar/gzip output varies by host).
mkdir -p "$WORK/manifest"
go run ./scripts/releasesign manifest -version "$VERSION" -dir "$WORK/bin" -out "$WORK/manifest/release.txt"
if [ -n "${SIGN_KEY:-}" ]; then
  go run ./scripts/releasesign sign -key "$SIGN_KEY" -in "$WORK/manifest/release.txt" -out "$WORK/manifest/release.txt.sig"
  mkdir -p "$RELEASE_DIR"
  cp "$WORK/manifest/release.txt" "$WORK/manifest/release.txt.sig" "$RELEASE_DIR/"
  echo "signed release $VERSION -> $RELEASE_DIR/release.txt{,.sig}"
fi

cd "$OUT"
if command -v sha256sum >/dev/null 2>&1; then SUM="sha256sum"; else SUM="shasum -a 256"; fi
$SUM tally_*.tar.gz > checksums.txt
printf '%s\n' "$VERSION" > version.txt
rm -f release.txt release.txt.sig
cd "$AGENT_DIR"

# (No cmp/diff dependency: release signing runs on machines that may not ship them.)
if [ -f "$RELEASE_DIR/release.txt" ] && [ -f "$RELEASE_DIR/release.txt.sig" ] &&
  go run ./scripts/releasesign verify -in "$RELEASE_DIR/release.txt" -sig "$RELEASE_DIR/release.txt.sig" -match "$WORK/manifest/release.txt"; then
  cp "$RELEASE_DIR/release.txt" "$RELEASE_DIR/release.txt.sig" "$OUT/"
  echo "published signed release manifest for $VERSION (agents will update to it)"
else
  echo "build-release: WARNING: this build does not match the signed manifest in agent/release/;" >&2
  echo "build-release: release.txt is NOT published, so installed agents will not update to it." >&2
  echo "build-release: (sign agent changes with scripts/sign-release.sh; the pre-commit hook does this)" >&2
  echo "build-release: this build's manifest:" >&2
  cat "$WORK/manifest/release.txt" >&2
fi

if [ -d "$AGENT_DIR/../web/public" ]; then
  cp internal/pricing/pricing.json "$AGENT_DIR/../web/public/pricing.json"
fi
echo "wrote $(cd "$OUT" && pwd)/{tally_*.tar.gz,checksums.txt,version.txt} + web/public/pricing.json"
