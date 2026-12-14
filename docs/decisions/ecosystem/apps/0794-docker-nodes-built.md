# Docker on nodes: built (#794 to #796, 2026-12-09)

- **Status:** decided
- **Issues:** #794, #795, #796
- **Date:** 2026-12-09
- **Principles:** UX-2, UX-3, ECO-3
- **Split from:** [Docker on nodes (#795, #796)](0795-docker-nodes.md), which holds the proposal of the [Direction of 2026-12-06](../directions/2026-12-06-direction-store-section-automations-across-nodes-opaque-addresses.md) (#1001)

- **Done (#794 to #796):** the hub keeps the runtime install per node in memory (`runtime_op` in the overview, ten minutes after it ends); a second install on the same node is refused; the page follows it by polling every three seconds and asks the daemon when it ends. `GET /api/apps/runtimes` feeds the blue notice, from the nodes' last reports, so no helper is woken; an unreported node is "not known", never "missing" (UX-2). The cause of the maintainer's "ready when it was not" was not reproduced: the code only sets `ready` when the daemon was checked and runs (`Finish`), now covered by a test. Apps are a section title with a count and a grid of cards, not one card. A restart of the hub forgets a running install's state; the runtime read afterwards is the truth.
