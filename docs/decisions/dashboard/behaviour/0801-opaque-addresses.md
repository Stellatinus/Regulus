# Opaque addresses (#801)

- **Status:** proposed
- **Issues:** #801
- **Date:** 2026-12-06 (first in git history)
- **Principles:** NODE-6
- **Moved from:** `docs/decisions.md`, "Opaque addresses (#801)" (#990)

- **Proposed:** the dashboard address holds a **stable, non-reversible handle** instead of the agent id. The part after `#` is never sent to the hub or its logs, so the aim is defence in depth against people, screenshots and history. **Open:** derived from a hub-held key or stored at random; it must be the same on a redundant hub (#103; NODE-6 names handles); old addresses are accepted once and rewritten.

**Not verified:** nothing above has run; the Docker install and a custom app on a second server are #741, #742 and #755.
