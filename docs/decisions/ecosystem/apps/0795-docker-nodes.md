# Docker on nodes (#795, #796)

- **Status:** decided
- **Issues:** #795, #796
- **Date:** 2026-12-06 (first in git history)
- **Principles:** to be filled in by #1001
- **Moved from:** `docs/decisions.md`, "Docker on nodes (#795, #796)" (#990)

- **Proposed:** one blue notice about all nodes that lack Docker, naming them and saying no app can be installed there.
- **Bug, decided to fix:** the install state must live on the hub (per node, with its result), not in the page's memory; "ready" only when the daemon answered. Cause *to be confirmed*: the page's `busy` state is local and the status is not polled during an install.

- **Done (#794 to #796):** the hub keeps the runtime install per node in memory (`runtime_op` in the overview, ten minutes after it ends); a second install on the same node is refused; the page follows it by polling every three seconds and asks the daemon when it ends. `GET /api/apps/runtimes` feeds the blue notice, from the nodes' last reports, so no helper is woken; an unreported node is "not known", never "missing". The cause of the maintainer's "ready when it was not" was not reproduced: the code only sets `ready` when the daemon was checked and runs (`Finish`), now covered by a test. Apps are a section title with a count and a grid of cards, not one card. A restart of the hub forgets a running install's state; the runtime read afterwards is the truth.
