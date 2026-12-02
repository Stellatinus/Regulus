#!/bin/sh
# Sets the mode of the broken example plugin (#627, docs/plugins/test-plugin.md):
#   scripts/example-broken.sh <mode> [data dir]
# The data directory is where the hub keeps the plugin's data
# (<hub data dir>/plugins-data/example-broken), found from REGULUS_DATA_DIR when
# it is not given. Modes: ok, unhealthy, slow-health, exit-now, crash-after:<s>,
# crash-loop, hang-start.
set -eu
mode="${1:?usage: example-broken.sh <mode> [data dir]}"
dir="${2:-${REGULUS_DATA_DIR:-data}/plugins-data/example-broken}"
case "$mode" in
ok | unhealthy | slow-health | exit-now | crash-loop | hang-start | crash-after:[0-9]*) ;;
*) echo "unknown mode: $mode" >&2; exit 2 ;;
esac
mkdir -p "$dir"
printf '%s\n' "$mode" > "$dir/mode"
echo "example-broken is now in mode $mode ($dir/mode)"
