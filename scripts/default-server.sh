#!/bin/sh
# Print the server URL that agent builds bake in as their default. First match wins:
#   1. $TALLY_DEFAULT_SERVER
#   2. TALLY_DEFAULT_SERVER in the private deploy file ($TALLY_DEPLOY_ENV, default
#      <repo>/.deploy/deploy.env, which is gitignored; see deploy.env.example)
#   3. NEXT_PUBLIC_APP_URL in web/.env.local (the URL the web app is served at)
#   4. http://localhost:3000
# Every build path (make, build-release.sh, sign-release.sh, build-agent.sh) asks this
# script, so a signed release and the server's rebuild of it always agree.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
value() { # value KEY FILE: last KEY=... line, without quotes or a trailing slash
  [ -f "$2" ] || return 0
  sed -n "s/^[[:space:]]*$1=//p" "$2" | tail -n 1 | sed -e 's/^["'"'"']//' -e 's/["'"'"'][[:space:]]*$//' -e 's/[[:space:]]*$//' -e 's:/*$::'
}
server="${TALLY_DEFAULT_SERVER:-}"
[ -n "$server" ] || server=$(value TALLY_DEFAULT_SERVER "${TALLY_DEPLOY_ENV:-$root/.deploy/deploy.env}")
[ -n "$server" ] || server=$(value NEXT_PUBLIC_APP_URL "$root/web/.env.local")
printf '%s\n' "${server:-http://localhost:3000}"
