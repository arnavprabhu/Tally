import { RELEASE_KEY_RE, RELEASE_PUBLIC_KEYS } from "@/lib/release-keys";
import { getAppUrl } from "@/lib/server/url";

// Only well-formed base64 keys are ever embedded in the script.
const KEYS = RELEASE_PUBLIC_KEYS.filter((k) => RELEASE_KEY_RE.test(k));

// GET /install.sh — `curl -fsSL <APP_URL>/install.sh | sh`
// The serving URL is baked in as the default server; TALLY_SERVER overrides it.

function script(server: string): string {
  return `#!/bin/sh
# Tally agent installer — ${server}
#   curl -fsSL ${server}/install.sh | sh
# Installs the binary, then the background service (launchd / systemd / cron), which
# idles until \`tally login\` and keeps itself updated daily.
# Interactive installs ask before installing the service. Updates are only taken from
# releases signed with the maintainer's offline key (the agent verifies them itself).
# Env overrides: TALLY_SERVER, TALLY_INSTALL_DIR, TALLY_DOWNLOAD_BASE, TALLY_VERSION,
#   TALLY_SKIP_SERVICE=1 (binary only), TALLY_YES=1 (don't ask), TALLY_AUTO_UPDATE=0
#   (no daily self-update), TALLY_QUIET=1, TALLY_ALLOW_ROOT=1
set -eu

DEFAULT_SERVER='${server}'
TALLY_SERVER="\${TALLY_SERVER:-$DEFAULT_SERVER}"
TALLY_SERVER="\${TALLY_SERVER%/}"
DOWNLOAD_BASE="\${TALLY_DOWNLOAD_BASE:-$TALLY_SERVER/downloads}"
DOWNLOAD_BASE="\${DOWNLOAD_BASE%/}"

say() { [ -n "\${TALLY_QUIET:-}" ] || printf '%s\\n' "$*"; }
warn() { printf 'tally-install: %s\\n' "$*" >&2; }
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

# tally is a per-user install. \`curl … | sudo sh\` would leave root-owned files in
# your home and a service registered for root; run as root directly for a root install.
if [ "$(id -u)" = 0 ] && [ -z "\${TALLY_ALLOW_ROOT:-}" ]; then
  if [ "$os" = darwin ]; then
    err "do not run the installer with sudo/as root on macOS — run it as your normal user"
  fi
  if [ -n "\${SUDO_USER:-}" ]; then
    err "do not pipe the installer into sudo — run it as your normal user (or as root directly, e.g. sudo -i, for a root install)"
  fi
fi

if [ -n "\${TALLY_INSTALL_DIR:-}" ]; then
  dir="$TALLY_INSTALL_DIR"
else
  dir="$HOME/.local/bin"
fi

asset="tally_\${os}_\${arch}.tar.gz"
if [ -n "\${TALLY_VERSION:-}" ]; then
  base="$DOWNLOAD_BASE/$TALLY_VERSION"
else
  base="$DOWNLOAD_BASE"
fi
url="$base/$asset"
sums_url="$base/checksums.txt"

tmp="$(mktemp -d 2>/dev/null || mktemp -d -t tally)"
trap 'rm -rf "$tmp"' EXIT INT TERM

fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 2 "$1" -o "$2"
  elif command -v wget >/dev/null 2>&1; then
    wget -q "$1" -O "$2"
  else
    err "need curl or wget"
  fi
}

say "Downloading $url"
fetch "$url" "$tmp/$asset" || err "download failed: $url"
fetch "$sums_url" "$tmp/checksums.txt" || err "could not download checksums: $sums_url"

# Verify the tarball against checksums.txt before extracting anything.
hash256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{ print $1 }'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{ print $1 }'
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "$1" | awk '{ print $NF }'
  else
    err "need sha256sum, shasum or openssl to verify the download"
  fi
}
want="$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1; exit }' "$tmp/checksums.txt")"
[ -n "$want" ] || err "no checksum for $asset in $sums_url"
got="$(hash256 "$tmp/$asset")"
[ -n "$got" ] || exit 1
[ "$got" = "$want" ] || err "checksum mismatch for $asset (expected $want, got $got). Not installing."
say "Verified sha256 $got"

# Extract only the binary (never arbitrary paths from the archive).
mkdir "$tmp/x"
tar -xzf "$tmp/$asset" -C "$tmp/x" tally || err "could not extract the tally binary from $asset"
bin="$tmp/x/tally"
[ -f "$bin" ] && [ ! -L "$bin" ] || err "archive did not contain a tally binary"

# Signed release manifest: the same offline ed25519 key the agent's updater trusts
# signs release.txt, which lists the sha256 of every platform's binary. The extracted
# binary must match it. The signature itself is checked when an ed25519-capable
# OpenSSL (3.x) is available; macOS's bundled LibreSSL is not, so there the binary is
# still matched against the manifest but the manifest's signature is not checked.
# (This script comes from the same server, so verify it out of band if that matters
# to you: the public key is published at ${server}/docs#verify.)
if [ -z "\${TALLY_VERSION:-}" ] && fetch "$base/release.txt" "$tmp/release.txt" 2>/dev/null &&
  fetch "$base/release.txt.sig" "$tmp/release.txt.sig" 2>/dev/null; then
  ossl=""
  for c in openssl /opt/homebrew/opt/openssl@3/bin/openssl /usr/local/opt/openssl@3/bin/openssl /opt/homebrew/bin/openssl; do
    if command -v "$c" >/dev/null 2>&1 &&
      printf '%s\\n' "-----BEGIN PUBLIC KEY-----" "MCowBQYDK2VwAyEA${KEYS[0]}" "-----END PUBLIC KEY-----" |
      "$c" pkey -pubin -noout >/dev/null 2>&1; then
      ossl="$c"
      break
    fi
  done
  if [ -n "$ossl" ]; then
    "$ossl" base64 -d -A -in "$tmp/release.txt.sig" -out "$tmp/release.sig.bin" 2>/dev/null || err "malformed release.txt.sig"
    sig_ok=""
    for k in ${KEYS.join(" ")}; do
      printf '%s\\n' "-----BEGIN PUBLIC KEY-----" "MCowBQYDK2VwAyEA$k" "-----END PUBLIC KEY-----" > "$tmp/release.pub"
      if "$ossl" pkeyutl -verify -pubin -inkey "$tmp/release.pub" -rawin -in "$tmp/release.txt" \\
        -sigfile "$tmp/release.sig.bin" >/dev/null 2>&1; then
        sig_ok=1
        break
      fi
    done
    [ -n "$sig_ok" ] || err "release.txt signature is NOT valid for the published release key. Not installing."
    say "Verified release signature (ed25519)"
  fi
  want_bin="$(awk -v p="\${os}_\${arch}" '$1 == "sha256" && $2 == p { print $3; exit }' "$tmp/release.txt")"
  [ -n "$want_bin" ] || err "release.txt has no entry for \${os}_\${arch}"
  got_bin="$(hash256 "$bin")"
  [ -n "$got_bin" ] || exit 1
  [ "$got_bin" = "$want_bin" ] || err "the binary does not match the signed release manifest (expected $want_bin, got $got_bin). Not installing."
  say "Binary matches the signed release manifest"
else
  say "note: no signed release manifest for this build; verified against checksums.txt only"
fi

mkdir -p "$dir" || err "cannot create $dir"
chmod 0755 "$bin"
mv -f "$bin" "$dir/tally.new" 2>/dev/null || cp "$bin" "$dir/tally.new" || err "cannot write to $dir (set TALLY_INSTALL_DIR)"
mv -f "$dir/tally.new" "$dir/tally"

"$dir/tally" version >/dev/null 2>&1 || err "the installed binary does not run on this machine ($os/$arch)"
say ""
say "Installed: $dir/tally ($("$dir/tally" version 2>/dev/null))"

# Tell a machine that is not linked yet which server it belongs to, so a plain
# \`tally login\` goes to this install. (Agents before 0.3.17 have no \`server\` command.)
if "$dir/tally" status 2>/dev/null | grep -q "not logged in"; then
  "$dir/tally" server "$TALLY_SERVER" >/dev/null 2>&1 || true
fi

# Called by \`tally update\` / the daemon's self-update: they restart the service themselves.
if [ -n "\${TALLY_SKIP_SERVICE:-}\${TALLY_NO_SERVICE:-}" ]; then
  exit 0
fi

case ":$PATH:" in
  *":$dir:"*) tally_cmd="tally" ;;
  *)
    tally_cmd="$dir/tally"
    say ""
    say "$dir is not on your PATH. Add it with:"
    say "  echo 'export PATH=\\"$dir:\\$PATH\\"' >> ~/.profile   # or ~/.zshrc / ~/.bashrc"
    ;;
esac

# Background service: starts now and at every boot/login, waits until this machine is
# linked, then syncs every few minutes and updates itself daily. Re-running the
# installer re-registers it on the new binary.
service_ok=""
want_service=1
say ""
if [ -n "\${CI:-}" ]; then
  say "CI detected: skipping the background service (run: $tally_cmd service install)"
  want_service=""
elif [ -z "\${TALLY_YES:-}" ] && [ -t 1 ] && (exec </dev/tty) 2>/dev/null; then
  # Interactive install: ask before registering something that runs at every login.
  printf 'Install the background service (syncs every few minutes, starts at login, updates itself daily)? [Y/n] '
  read -r answer </dev/tty || answer=""
  case "$answer" in
    [nN]*) want_service=""; say "Skipped. Start it later with: $tally_cmd service install" ;;
  esac
fi
if [ -n "$want_service" ]; then
  if "$dir/tally" service install; then
    service_ok=1
    say "Remove it any time with: $tally_cmd service uninstall"
  else
    warn "could not install the background service; tally is installed — start it later with: $tally_cmd service install"
  fi
fi

say ""
if "$dir/tally" status 2>/dev/null | grep -q "not logged in"; then
  say "Next: link this machine to your Tally account"
  say "  $tally_cmd login --server $TALLY_SERVER"
  if [ -n "$service_ok" ]; then
    say "The background service is already running and starts syncing as soon as you log in."
  fi
else
  say "This machine is already linked. Check it with: $tally_cmd status"
fi
`;
}

// Only a bare scheme://host[:port] is ever embedded in the script.
const SAFE_ORIGIN = /^https?:\/\/(\[[0-9a-fA-F:.]+\]|[A-Za-z0-9.-]+)(:\d{1,5})?$/;

export async function GET(req: Request) {
  let server: string;
  try {
    server = getAppUrl(req);
  } catch {
    return new Response("installer unavailable: server URL is not configured\n", { status: 503 });
  }
  if (!SAFE_ORIGIN.test(server)) {
    return new Response("installer unavailable: server URL is invalid\n", { status: 503 });
  }
  return new Response(script(server), {
    headers: {
      "Content-Type": "text/x-shellscript; charset=utf-8",
      "Cache-Control": "no-store",
      "X-Content-Type-Options": "nosniff",
    },
  });
}
