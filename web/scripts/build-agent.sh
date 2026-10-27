#!/bin/sh
# Build the tally agent tarballs into public/downloads/ (served by /install.sh).
# The tarballs are gitignored, so git-triggered Vercel builds must compile them.
# Runs as part of `vercel-build`; installs the Go toolchain from go.mod if missing.
set -eu
cd "$(dirname "$0")/.."
WEB_DIR=$(pwd)
AGENT_DIR="$WEB_DIR/../agent"

[ -d "$AGENT_DIR" ] || { echo "build-agent: $AGENT_DIR not found" >&2; exit 1; }

GO_VERSION=$(awk '/^go /{print $2; exit}' "$AGENT_DIR/go.mod")
if ! command -v go >/dev/null 2>&1; then
  case "$(uname -m)" in
    x86_64 | amd64) goarch=amd64 ;;
    arm64 | aarch64) goarch=arm64 ;;
    *) echo "build-agent: unsupported arch $(uname -m)" >&2; exit 1 ;;
  esac
  goos=$(uname -s | tr '[:upper:]' '[:lower:]')
  GOROOT_DIR="${TMPDIR:-/tmp}/go-$GO_VERSION"
  if [ ! -x "$GOROOT_DIR/go/bin/go" ]; then
    echo "build-agent: installing go$GO_VERSION ($goos/$goarch)"
    mkdir -p "$GOROOT_DIR"
    curl -fsSL "https://go.dev/dl/go$GO_VERSION.$goos-$goarch.tar.gz" | tar -xz -C "$GOROOT_DIR"
  fi
  PATH="$GOROOT_DIR/go/bin:$PATH"
  export PATH
fi
export GOTOOLCHAIN=local
export GOCACHE="${GOCACHE:-${TMPDIR:-/tmp}/tally-gocache}"
export GOMODCACHE="${GOMODCACHE:-${TMPDIR:-/tmp}/tally-gomodcache}"

go version
OUT="$WEB_DIR/public/downloads" sh "$AGENT_DIR/scripts/build-release.sh"
