#!/bin/sh
# Manage and render Tally release notes from CHANGELOG.md.
#
#   scripts/release-notes.sh extract <version> [changelog]
#       Print the markdown body of the "## vX.Y.Z" section; exits 1 if missing/empty.
#       Pass "-" as [changelog] to read from stdin.
#   scripts/release-notes.sh has-unreleased [changelog]
#       Exit 0 if "## Unreleased" has non-empty content, else 1.
#       Pass "-" as [changelog] to read from stdin.
#   scripts/release-notes.sh promote <version> [date] [changelog]
#       Promote "## Unreleased" into "## vX.Y.Z — YYYY-MM-DD", leaving an empty
#       "## Unreleased" heading above it.
#   scripts/release-notes.sh github <tag> [release.txt] [changelog]
#       Render the full GitHub Release body (notes from CHANGELOG.md or commit-log
#       fallback, self-hosted upgrade instructions, and optional signed manifest).
set -eu

root=$(git rev-parse --show-toplevel 2>/dev/null || (cd "$(dirname "$0")/.." && pwd))
default_changelog="$root/CHANGELOG.md"

strip_v() {
  printf '%s\n' "${1#v}"
}

# Extract the body of a "## ..." section matching an exact title ("Unreleased" or "vX.Y.Z").
# Reads from $2 (or stdin if "-"). Strips leading/trailing blank lines.
extract_section() {
  target="$1"
  file="${2:-$default_changelog}"
  if [ "$file" != "-" ] && [ ! -f "$file" ]; then
    return 1
  fi
  awk_prog='
    BEGIN {
      in_sec = 0
      n = 0
      # Case-insensitive match for Unreleased; exact version match otherwise.
      is_unrel = (tolower(target) == "unreleased")
    }
    /^##[[:space:]]+/ {
      if (in_sec) {
        exit
      }
      hdr = $0
      sub(/^##[[:space:]]+/, "", hdr)
      # Strip optional surrounding brackets around version/Unreleased: "## [v0.3.21]"
      sub(/^\[/, "", hdr)
      sub(/\].*$/, "", hdr)
      # Keep first whitespace-delimited token ("v0.3.21", "0.3.21", "Unreleased")
      sub(/[[:space:]].*$/, "", hdr)
      if (is_unrel) {
        if (tolower(hdr) == "unreleased") {
          in_sec = 1
          next
        }
      } else {
        sub(/^v/, "", hdr)
        if (hdr == target) {
          in_sec = 1
          next
        }
      }
      next
    }
    in_sec {
      lines[++n] = $0
    }
    END {
      if (!in_sec) exit 1
      start = 1
      while (start <= n && lines[start] ~ /^[[:space:]]*$/) start++
      end = n
      while (end >= start && lines[end] ~ /^[[:space:]]*$/) end--
      if (start > end) exit 1
      # Ensure there is at least one non-comment, non-blank line.
      has_text = 0
      in_comment = 0
      for (i = start; i <= end; i++) {
        l = lines[i]
        gsub(/<!--.*-->/, "", l)
        if (l ~ /<!--/) { in_comment = 1; sub(/<!--.*/, "", l) }
        if (in_comment) {
          if (lines[i] ~ /-->/) { in_comment = 0; l = lines[i]; sub(/.*-->/, "", l) }
          else { l = "" }
        }
        if (l !~ /^[[:space:]]*$/) { has_text = 1; break }
      }
      if (!has_text) exit 1
      for (i = start; i <= end; i++) print lines[i]
    }
  '
  if [ "$file" = "-" ]; then
    awk -v target="$target" "$awk_prog"
  else
    awk -v target="$target" "$awk_prog" "$file"
  fi
}

cmd="${1:-}"
case "$cmd" in
  extract)
    [ $# -ge 2 ] || { echo "usage: $0 extract <version> [changelog]" >&2; exit 2; }
    ver=$(strip_v "$2")
    extract_section "$ver" "${3:-$default_changelog}"
    ;;

  has-unreleased)
    extract_section "Unreleased" "${2:-$default_changelog}" >/dev/null
    ;;

  promote)
    [ $# -ge 2 ] || { echo "usage: $0 promote <version> [date] [changelog]" >&2; exit 2; }
    ver=$(strip_v "$2")
    date_str="${3:-$(date -u +%Y-%m-%d)}"
    file="${4:-$default_changelog}"
    extract_section "Unreleased" "$file" >/dev/null || {
      echo "release-notes: no unreleased notes in $file to promote" >&2
      exit 1
    }
    tmp=$(mktemp "${TMPDIR:-/tmp}/tally-changelog.XXXXXX")
    trap 'rm -f "$tmp"' EXIT
    awk -v ver="v$ver" -v dt="$date_str" '
      BEGIN { done = 0 }
      !done && /^##[[:space:]]+\[?[Uu]nreleased\]?([[:space:]]|$)/ {
        print "## Unreleased"
        print ""
        print "## " ver " — " dt
        done = 1
        next
      }
      { print }
      END { if (!done) exit 1 }
    ' "$file" > "$tmp"
    mv "$tmp" "$file"
    ;;

  github)
    [ $# -ge 2 ] || { echo "usage: $0 github <tag> [release.txt] [changelog]" >&2; exit 2; }
    tag="$2"
    ver=$(strip_v "$tag")
    manifest="${3:-}"
    file="${4:-$default_changelog}"

    if notes=$(extract_section "$ver" "$file" 2>/dev/null); then
      printf '%s\n' "$notes"
    else
      echo "### Changes"
      echo
      prev=$(git -C "$root" describe --tags --abbrev=0 --match 'v*' "${tag}^" 2>/dev/null || true)
      if [ -n "$prev" ]; then
        git -C "$root" log --no-merges --pretty='- %s' "${prev}..${tag}"
      else
        git -C "$root" log -1 --pretty='- %s' "$tag"
      fi
    fi

    echo
    echo "---"
    echo
    echo "**Self-hosted servers:** run \`sh scripts/update.sh\` in your checkout and restart the dashboard. Your agents then update themselves from your server."

    if [ -n "$manifest" ] && [ -f "$manifest" ]; then
      echo
      echo "<details>"
      echo "<summary>Signed release manifest (<code>release.txt</code>)</summary>"
      echo
      echo '```'
      cat "$manifest"
      echo '```'
      echo "</details>"
    fi
    ;;

  *)
    echo "usage: $0 {extract|has-unreleased|promote|github} ..." >&2
    exit 2
    ;;
esac
