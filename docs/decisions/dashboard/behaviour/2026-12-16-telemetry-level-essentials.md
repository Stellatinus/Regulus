# The telemetry level "Partial" becomes "Essentials", with cards the person chooses (#613)

- **Status:** decided
- **Issues:** #613
- **Date:** 2026-12-16
- **Principles:** UX-6, UPD-2, ENG-1
- **Contradicts:** ARCH-9, the choice of cards is kept in this browser like the level next to it (#614, [the batch decision](0494-dashboard-front-end-batch-twelve-small-issues-one.md); the move to the hub is #1054)

The maintainer decided (in the issue, 2026-12-16):

- **Partial is renamed Essentials.** The node window's levels are **Essentials**, **Complete** and **Urgent only**. Complete shows the four cards, Urgent only the cards past their threshold.
- **The cards of Essentials are chosen by the person**, from CPU, Memory, Disk and Network; the default is CPU and memory, as Partial showed them. At least one card stays on, because a level with no card would show nothing. The choice is made with ticks under the level switch in the node window (the person's own choice) and in Settings, Metrics and telemetry (the default for every node; setting it clears the own choice, as for the level).
- **Stored values keep working (UPD-2).** A level stored as `partial`, as the own choice or as the default, is read as `essentials`; unknown card ids in a stored list are dropped and an empty list falls back to the default. Nothing is rewritten on the browser until the person changes it.
- **Where it lives.** `regulus.node.essentials` and `regulus.node.essentials.default` in `localStorage`, a comma list of card ids, next to `level` and `loadAvg` (nodePrefs.ts). Hub storage (ARCH-9) is the open item #1054 for all three together; keeping one place for all node window preferences avoids a half-moved state.
- **GPU is not part of this.** It was added later as its own issue ([#1205](../../monitoring/metrics/1205-gpu-telemetry.md)): a fifth card on the nodes that report a dedicated GPU.

**Not verified:** unit and component tests in jsdom only; not seen on a real browser or machine.
