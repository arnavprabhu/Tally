#!/bin/sh
# Update this Tally server checkout to the latest version: pull, install, migrate the
# database, rebuild the agent downloads and the dashboard. Restart the dashboard after.
# Agents installed from this server then update themselves (within a day, or right away
# with `tally update`).
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
before=$(cat agent/VERSION)
git pull --ff-only
cd web
pnpm install --frozen-lockfile
pnpm db:migrate
pnpm build:agent
pnpm build
after=$(cat ../agent/VERSION)
echo
echo "Tally is built (agent $before -> $after)."
echo "Restart the dashboard to finish: pnpm start, or restart your service."
