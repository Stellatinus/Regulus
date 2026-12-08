#!/usr/bin/env bash
# Builds the dashboard as ONE self-contained HTML file with a fake hub inside
# (dashboard/demo/mock.ts): invented servers, live-looking metrics, users and
# settings, no network needed. Meant for handing the interface alone to a
# designer or an AI tool without the rest of the repository.
#
#   scripts/export-dashboard-html.sh [output-file]
#
# The default output is dist/regulus-dashboard.html. The file is built from the
# real dashboard sources, so rerun it after the interface changes. It is not
# served by the hub and does not touch internal/webui/dist.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
out="${1:-$root/dist/regulus-dashboard.html}"

cd "$root/dashboard"
[ -d node_modules ] || npm ci --ignore-scripts
npx vite build -c vite.demo.config.ts

mkdir -p "$(dirname "$out")"
cp dist-demo/regulus-dashboard.html "$out"
echo "wrote $out ($(du -h "$out" | cut -f1))"
