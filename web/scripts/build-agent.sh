#!/bin/sh
# Build the tally agent tarballs into public/downloads/ (served by /install.sh).
# The tarballs are gitignored, so git-triggered Vercel builds must compile them.
# Runs as part of `vercel-build`. Without a Go toolchain it bootstraps the exact Go
# version from go.mod, verified against the sha256 pinned below; with any other Go
# installed, build-release.sh's GOTOOLCHAIN pin makes the go command fetch the exact
# toolchain itself (checksum-verified via the Go checksum database).
set -eu
cd "$(dirname "$0")/.."
WEB_DIR=$(pwd)
AGENT_DIR="$WEB_DIR/../agent"

[ -d "$AGENT_DIR" ] || { echo "build-agent: $AGENT_DIR not found" >&2; exit 1; }

GO_VERSION=$(awk '/^go /{print $2; exit}' "$AGENT_DIR/go.mod")

# sha256 of the official archives (https://go.dev/dl/?mode=json). Update together with go.mod.
go_sha256() {
  case "$1" in
    go1.27.3.linux-amd64.tar.gz) echo 65efbc80fdc1fa2cd2631cad5b481777a68e8725f34e89f50fc6ac714e379b40 ;;
    go1.27.3.linux-arm64.tar.gz) echo a06e99309dbcbdca1a8ccd2282c3ee146e55930886e26b4f1193269587165f49 ;;
    go1.27.3.darwin-arm64.tar.gz) echo dd3908cf20959d798c1e06ebe5b72213f0505ce01373b40ce3110975a6cd99c2 ;;
    go1.27.3.darwin-amd64.tar.gz) echo b6f8e931e4ab497fcde6da8ae4499a58f9d258e55c8a80824a516eae5950a750 ;;
    *) echo "" ;;
  esac
}

if ! command -v go >/dev/null 2>&1; then
  case "$(uname -m)" in
    x86_64 | amd64) goarch=amd64 ;;
    arm64 | aarch64) goarch=arm64 ;;
    *) echo "build-agent: unsupported arch $(uname -m)" >&2; exit 1 ;;
  esac
  goos=$(uname -s | tr '[:upper:]' '[:lower:]')
  archive="go$GO_VERSION.$goos-$goarch.tar.gz"
  want=$(go_sha256 "$archive")
  [ -n "$want" ] || { echo "build-agent: no pinned sha256 for $archive — add it to go_sha256 in $0" >&2; exit 1; }
  GOROOT_DIR="${TMPDIR:-/tmp}/go-$GO_VERSION"
  if [ ! -x "$GOROOT_DIR/go/bin/go" ]; then
    echo "build-agent: installing go$GO_VERSION ($goos/$goarch)"
    mkdir -p "$GOROOT_DIR"
    curl -fsSL "https://go.dev/dl/$archive" -o "$GOROOT_DIR/$archive"
    if command -v sha256sum >/dev/null 2>&1; then
      got=$(sha256sum "$GOROOT_DIR/$archive" | awk '{print $1}')
    else
      got=$(shasum -a 256 "$GOROOT_DIR/$archive" | awk '{print $1}')
    fi
    if [ "$got" != "$want" ]; then
      rm -f "$GOROOT_DIR/$archive"
      echo "build-agent: sha256 mismatch for $archive (got $got, want $want)" >&2
      exit 1
    fi
    tar -xzf "$GOROOT_DIR/$archive" -C "$GOROOT_DIR"
    rm -f "$GOROOT_DIR/$archive"
  fi
  PATH="$GOROOT_DIR/go/bin:$PATH"
  export PATH
fi
export GOCACHE="${GOCACHE:-${TMPDIR:-/tmp}/tally-gocache}"
export GOMODCACHE="${GOMODCACHE:-${TMPDIR:-/tmp}/tally-gomodcache}"

OUT="$WEB_DIR/public/downloads" sh "$AGENT_DIR/scripts/build-release.sh"
