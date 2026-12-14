# The example plugin, and what regulus-plugins#2 could and could not deliver

- **Status:** partly done
- **Issues:** #2
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ECO-2, ECO-1
- **Moved from:** `docs/decisions.md`, "The example plugin, and what regulus-plugins#2 could and could not deliver" (#990)

The issue asks for an example with an agent side and a widget, and a guide that covers the gRPC API and the widget. The plugin contract has only `Describe` and `Health`, and the widget loader (#21) and the host side of plugin features are not designed. So the example keeps its own state in its data directory, is healthy while that directory is writable and ships `ui/widgets.js` in the shape #21 proposes, marked provisional and loaded by nothing; the guide says so instead of describing an API that does not exist. `scripts/package-plugin.sh` makes a `<id>_<version>_<os>_<arch>.tar.gz` with a checksum, unpacked into the plugins directory; the name and layout are provisional until regulus-plugins#1. The `.gitignore` now ignores `plugins/*/bin/`, which the guide already claimed it did.

Since #566 there is no agent side to show: plugins run on hubs only (ECO-2, [Plugins are on the hubs only: the agent-side runtime is removed (#566)](0566-plugins-hubs-only-agent-side-runtime-removed.md)).
