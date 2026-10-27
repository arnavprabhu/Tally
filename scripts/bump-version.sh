#!/bin/sh
# Bump the agent version (agent/VERSION, semver MAJOR.MINOR.PATCH).
#   scripts/bump-version.sh            # patch: 0.2.3 -> 0.2.4
#   scripts/bump-version.sh minor      # 0.2.3 -> 0.3.0
#   scripts/bump-version.sh major      # 0.2.3 -> 1.0.0
# The pre-commit hook (.githooks/pre-commit) runs the patch bump automatically for any
# commit that changes agent code; run minor/major yourself for feature/breaking releases.
set -eu
root=$(git rev-parse --show-toplevel 2>/dev/null || (cd "$(dirname "$0")/.." && pwd))
file="$root/agent/VERSION"
cur=$(tr -d ' \n\r' < "$file")
IFS=. read -r major minor patch <<EOF
$cur
EOF
case "${1:-patch}" in
  major) major=$((major + 1)); minor=0; patch=0 ;;
  minor) minor=$((minor + 1)); patch=0 ;;
  patch) patch=$((patch + 1)) ;;
  *) echo "usage: $0 [patch|minor|major]" >&2; exit 2 ;;
esac
printf '%s.%s.%s\n' "$major" "$minor" "$patch" > "$file"
echo "agent version $cur -> $major.$minor.$patch"
