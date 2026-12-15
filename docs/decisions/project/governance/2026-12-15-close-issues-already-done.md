# Issues that were already done are closed together (2026-12-15)

- **Status:** decided
- **Issues:** #393, #481, #489, #495, #530, #560, #568, #667, #980, #1023
- **Date:** 2026-12-15
- **Principles:** ENG-1, ENG-2, UX-2

An analysis of every open issue of the four repositories (2026-12-15) found issues whose work is already in `main` and which were never closed, because the pull request that did the work said `Refs` and not `Closes`, or because the work was spread over several pull requests. The maintainer checked the list and asked to close them in one pull request. This file is the record of why each one is closed (a pull request that closes ten issues needs one place that says so); it changes no code and no other document.

| Issue | Closed because | Where the work is |
|---|---|---|
| #393 | the browser tests run in Chromium, Firefox and WebKit | `docs/development.md`; commits `8b760d0`, `cee64a2` |
| #481 | restart and shut down of a node, with confirmation, the root helper and an audit entry | [decision 0452](../../node-ops/power/), `internal/power`, `dashboard/src/NodePower.tsx` |
| #489 | the slowest tests were shortened and the timings are documented | commits `e523f78`, `2902388` |
| #495 | an app is installed on a node chosen from the hub (`?node=`, helper operations, per-node state) | [apps.md](../../../apps.md), #824 |
| #530 | the progress bar with the current step, `GET /api/store/progress` | [plugins/store.md](../../../plugins/store.md) |
| #560 | answered: a plugin adds no item to the dock | [plugins/README.md](../../../plugins/README.md) |
| #568 | the maintainer ran the test of the Store page on a real hub and reported that it works | see below |
| #667 | the store checks the `requires` range of a plugin or app before installing and says which version is needed | `internal/store/store_test.go` (`TestCheckVersion`), `store.detail.incompatible` in the dashboard, [plugins/manifest.md](../../../plugins/manifest.md) |
| #980 | `docs/principles.md`, the Principles guard and `CODEOWNERS` exist | [0980](0980-principles-above-decisions.md) |
| #1023 | `docs/hub-redundancy.md` carries the decisions of 2026-12-13 and 2026-12-14 | [hub-redundancy.md](../../../hub-redundancy.md) |

**What the closing does not claim (ENG-1, ENG-2).**

- #568 was closed on the maintainer's word that the steps passed. The hub version, the browser and the screen reader were not written down, which the issue asked for, so no line is added to the [verification log](../../../verified-systems.md#verification-log) and nothing here counts as a verification of a stable major release.
- #667 has tests for a hub older than the requirement and for one newer (`hub too old`, `fine`), and the boundaries are in the table of `manifest.md`; there is no test case named for an equal version.
- #495 installs the app on the chosen node. The **Open** button already exists (#893) but the apps of Regulus-Apps do not yet declare `x-regulus.publish`, so a Store app shows no link to its web page: that is Stellatinus/Regulus-Apps#51.

**What stays open although it was looked at.**

- #479 (updates of each node): the apt packages, the progress and Regulus Mesh work; the release upgrade of Ubuntu is not done and is #870; the system card only checks (#911); there is no separate kernel card, a kernel arrives with the apt packages and the page says that a restart is required.
- Regulus-Plugins#30 (S.M.A.R.T. in the Disks card): built in Regulus-Plugins#71, never run on a real hub; the test is Regulus-Plugins#78.

**Tests live where the thing they test lives.** A `[Test]` issue about one plugin goes to Regulus-Plugins, about one app to Regulus-Apps, about one automation to Regulus-Automations; a test of the hub's own machinery (the Store, the runtime) stays here. #570 (the Disks plugin) is now Stellatinus/Regulus-Plugins#79 and #1176 (the Trilium Notes app) is Stellatinus/Regulus-Apps#52.

**Effort labels.** Every open issue carries one label `effort: low`, `effort: medium`, `effort: high` or `effort: testing` (2026-12-15): about 20 `low` issues fit in one batch, about 5 `medium`, a `high` is done alone, and a `[Test]` issue is `testing` because how long it takes depends on what the test finds.
