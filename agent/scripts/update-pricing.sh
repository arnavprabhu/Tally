#!/bin/sh
# Regenerate agent/internal/pricing/pricing.json from LiteLLM's price table (plus
# internal/pricing/overrides.json) and copy it to web/public/pricing.json (served by
# GET /api/pricing). This is the table a release ships; installed agents also refresh
# their own copy from the same source on every sync (pricing.Live), so this is only
# needed to give new installs a current starting point.
#   usage: scripts/update-pricing.sh [path-to-litellm.json]
# The existing pricing.json is the input for the price history: every price this run
# changes or drops is kept under "history" and stays in effect for usage before now.
set -eu
cd "$(dirname "$0")/.."
AGENT_DIR=$(pwd)
URL="https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json"
SRC="${1:-}"
if [ -z "$SRC" ]; then
  TMP=$(mktemp "${TMPDIR:-/tmp}/litellm.XXXXXX")
  trap 'rm -f "$TMP"' EXIT
  echo "fetching $URL"
  curl -fsSL "$URL" -o "$TMP"
  SRC="$TMP"
fi
go run ./scripts/genpricing -in "$SRC" -out internal/pricing/pricing.json
gofmt -l internal/pricing >/dev/null
if [ -d "$AGENT_DIR/../web/public" ]; then
  cp internal/pricing/pricing.json "$AGENT_DIR/../web/public/pricing.json"
  echo "copied to web/public/pricing.json"
fi
