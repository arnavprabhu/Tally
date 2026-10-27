#!/bin/sh
# Cross-compile tally for macOS + Linux and publish tarballs to web/public/downloads/.
#   scripts/build-release.sh                       # version from agent/VERSION
#   VERSION=1.2.3 TALLY_DEFAULT_SERVER=https://tally.example.com scripts/build-release.sh
set -eu
cd "$(dirname "$0")/.."
AGENT_DIR=$(pwd)
VERSION="${VERSION:-$(tr -d ' \n\r' < VERSION)}"
case "$VERSION" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "build-release: VERSION must be MAJOR.MINOR.PATCH, got '$VERSION'" >&2; exit 1 ;;
esac
SERVER="${TALLY_DEFAULT_SERVER:-https://tally.example.com}"
OUT="${OUT:-$AGENT_DIR/../web/public/downloads}"
TARGETS="${TARGETS:-darwin/arm64 darwin/amd64 linux/amd64 linux/arm64}"

mkdir -p "$OUT"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/tally-release.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

LDFLAGS="-s -w -X main.version=$VERSION -X main.defaultServer=$SERVER ${EXTRA_LDFLAGS:-}"
echo "tally $VERSION  server=$SERVER"
for t in $TARGETS; do
  os=${t%/*}; arch=${t#*/}
  dir="$WORK/${os}_${arch}"
  mkdir -p "$dir"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o "$dir/tally" ./cmd/tally
  cp internal/legal/THIRD_PARTY_NOTICES.txt "$dir/THIRD_PARTY_NOTICES.txt"
  tar -czf "$OUT/tally_${os}_${arch}.tar.gz" -C "$dir" tally THIRD_PARTY_NOTICES.txt
  printf '  %-14s %s\n' "$os/$arch" "$(du -h "$OUT/tally_${os}_${arch}.tar.gz" | cut -f1)"
done

cd "$OUT"
if command -v sha256sum >/dev/null 2>&1; then SUM="sha256sum"; else SUM="shasum -a 256"; fi
$SUM tally_*.tar.gz > checksums.txt
printf '%s\n' "$VERSION" > version.txt
cd "$AGENT_DIR"

if [ -d "$AGENT_DIR/../web/public" ]; then
  cp internal/pricing/pricing.json "$AGENT_DIR/../web/public/pricing.json"
fi
echo "wrote $(cd "$OUT" && pwd)/{tally_*.tar.gz,checksums.txt,version.txt} + web/public/pricing.json"
