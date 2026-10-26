import { getAppUrl } from "@/lib/server/url";

// GET /install.sh — `curl -fsSL <APP_URL>/install.sh | sh`
// The serving URL is baked in as the default server; TALLY_SERVER overrides it.

function script(server: string): string {
  return `#!/bin/sh
# Tally agent installer — ${server}
#   curl -fsSL ${server}/install.sh | sh
# Env overrides: TALLY_SERVER, TALLY_INSTALL_DIR, TALLY_DOWNLOAD_BASE, TALLY_VERSION
set -eu

DEFAULT_SERVER='${server}'
TALLY_SERVER="\${TALLY_SERVER:-$DEFAULT_SERVER}"
TALLY_SERVER="\${TALLY_SERVER%/}"
DOWNLOAD_BASE="\${TALLY_DOWNLOAD_BASE:-$TALLY_SERVER/downloads}"
DOWNLOAD_BASE="\${DOWNLOAD_BASE%/}"

say() { printf '%s\\n' "$*"; }
err() { printf 'tally-install: %s\\n' "$*" >&2; exit 1; }

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) err "unsupported OS: $(uname -s) (macOS and Linux only)" ;;
esac

case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) err "unsupported architecture: $(uname -m)" ;;
esac

# Apple Silicon running a Rosetta shell: prefer the native binary.
if [ "$os" = darwin ] && [ "$arch" = amd64 ]; then
  if [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then arch=arm64; fi
fi

if [ -n "\${TALLY_INSTALL_DIR:-}" ]; then
  dir="$TALLY_INSTALL_DIR"
else
  dir="$HOME/.local/bin"
fi

asset="tally_\${os}_\${arch}.tar.gz"
if [ -n "\${TALLY_VERSION:-}" ]; then
  url="$DOWNLOAD_BASE/$TALLY_VERSION/$asset"
else
  url="$DOWNLOAD_BASE/$asset"
fi

tmp="$(mktemp -d 2>/dev/null || mktemp -d -t tally)"
trap 'rm -rf "$tmp"' EXIT INT TERM

say "Downloading $url"
if command -v curl >/dev/null 2>&1; then
  curl -fsSL --retry 2 "$url" -o "$tmp/$asset" || err "download failed: $url"
elif command -v wget >/dev/null 2>&1; then
  wget -q "$url" -O "$tmp/$asset" || err "download failed: $url"
else
  err "need curl or wget"
fi

tar -xzf "$tmp/$asset" -C "$tmp" || err "could not extract $asset"
bin="$tmp/tally"
if [ ! -f "$bin" ]; then
  bin="$(find "$tmp" -type f -name tally 2>/dev/null | head -n 1)"
fi
[ -n "$bin" ] && [ -f "$bin" ] || err "archive did not contain a tally binary"

mkdir -p "$dir" || err "cannot create $dir"
chmod 0755 "$bin"
mv -f "$bin" "$dir/tally.new" 2>/dev/null || cp "$bin" "$dir/tally.new" || err "cannot write to $dir (set TALLY_INSTALL_DIR)"
mv -f "$dir/tally.new" "$dir/tally"
if [ "$os" = darwin ]; then xattr -d com.apple.quarantine "$dir/tally" 2>/dev/null || true; fi

say ""
say "Installed: $dir/tally ($("$dir/tally" version 2>/dev/null || echo "\${os}/\${arch}"))"

case ":$PATH:" in
  *":$dir:"*) tally_cmd="tally" ;;
  *)
    tally_cmd="$dir/tally"
    say ""
    say "$dir is not on your PATH. Add it with:"
    say "  echo 'export PATH=\\"$dir:\\$PATH\\"' >> ~/.profile   # or ~/.zshrc / ~/.bashrc"
    ;;
esac

say ""
say "Next steps:"
say "  $tally_cmd login --server $TALLY_SERVER   # link this machine to your Tally account"
say "  $tally_cmd service install                 # run the background sync daemon"
say "  $tally_cmd status"
`;
}

export async function GET(req: Request) {
  const server = getAppUrl(req).replace(/'/g, "");
  return new Response(script(server), {
    headers: {
      "Content-Type": "text/x-shellscript; charset=utf-8",
      "Cache-Control": "public, max-age=300",
      "X-Content-Type-Options": "nosniff",
    },
  });
}
