# Docker on nodes (#795, #796)

- **Status:** superseded
- **Superseded by:** [Docker on nodes: built (#794 to #796)](0794-docker-nodes-built.md), which built both points
- **Issues:** #795, #796
- **Date:** 2026-12-06 (first in git history)
- **Principles:** UX-2, UX-3
- **Moved from:** `docs/decisions.md`, "Docker on nodes (#795, #796)" (#990)

- **Proposed:** one blue notice about all nodes that lack Docker, naming them and saying no app can be installed there.
- **Bug, decided to fix:** the install state must live on the hub (per node, with its result), not in the page's memory; "ready" only when the daemon answered. Cause *to be confirmed*: the page's `busy` state is local and the status is not polled during an install.

What was built is in [Docker on nodes: built (#794 to #796)](0794-docker-nodes-built.md) (split, #1001).
