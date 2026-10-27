#!/bin/sh
# Regenerate the third-party license notices for the tally binary.
# Run after changing go.mod or porting more code from another project:
#   sh agent/scripts/gen-notices.sh
# Writes internal/legal/THIRD_PARTY_NOTICES.txt (embedded in the binary, shown by
# `tally licenses`) and web/public/legal/third-party-notices.txt (served on the site).
set -eu
cd "$(dirname "$0")/.."
AGENT_DIR=$(pwd)
OUT="$AGENT_DIR/internal/legal/THIRD_PARTY_NOTICES.txt"
WEB_OUT="$AGENT_DIR/../web/public/legal/third-party-notices.txt"
CODEXBAR="$AGENT_DIR/../references/CodexBar/LICENSE"

GOROOT_DIR=$(go env GOROOT)
GO_LICENSE=""
for f in "$GOROOT_DIR/LICENSE" "$(dirname "$GOROOT_DIR")/LICENSE"; do
  if [ -f "$f" ]; then GO_LICENSE="$f"; break; fi
done
[ -n "$GO_LICENSE" ] || { echo "gen-notices: Go LICENSE not found" >&2; exit 1; }
[ -f "$CODEXBAR" ] || { echo "gen-notices: $CODEXBAR not found" >&2; exit 1; }

section() {
  printf '\n================================================================================\n'
  printf '%s\n' "$1"
  printf '================================================================================\n\n'
}

{
  printf 'Third-party software notices for the Tally agent (tally)\n\n'
  printf 'The tally binary includes the open-source software listed below. Each\n'
  printf 'component is used under the license reproduced in its section. These notices\n'
  printf 'are also printed by `tally licenses`.\n'

  section "The Go Programming Language (standard library and runtime)"
  cat "$GO_LICENSE"

  section "CodexBar (https://github.com/steipete/CodexBar): portions of provider integrations are ported from this project"
  cat "$CODEXBAR"

  go list -deps -f '{{with .Module}}{{.Path}} {{.Version}} {{.Dir}}{{end}}' ./cmd/tally |
    sort -u | grep -v '^github.com/arnavprabhu/' |
    while read -r path version dir; do
      [ -n "$dir" ] || continue
      section "$path $version"
      for f in $(ls "$dir" | grep -iE '^(licen[cs]e|copying|notice|patents)' | sort); do
        if [ "$(ls "$dir" | grep -ciE '^(licen[cs]e|copying|notice|patents)')" -gt 1 ]; then
          printf -- '--- %s ---\n\n' "$f"
        fi
        cat "$dir/$f"
        printf '\n'
      done
    done
} > "$OUT"

mkdir -p "$(dirname "$WEB_OUT")"
cp "$OUT" "$WEB_OUT"
echo "wrote $OUT ($(wc -l < "$OUT" | tr -d ' ') lines) and $WEB_OUT"
