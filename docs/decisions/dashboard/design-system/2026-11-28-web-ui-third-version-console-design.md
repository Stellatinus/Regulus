# Web UI: the third version of the console design (2026-11-28)

- **Status:** status report
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-28
- **Principles:** UX-5, ECO-2
- **Moved from:** `docs/decisions.md`, "Web UI: the third version of the console design (2026-11-28)" (#990)

The maintainer handed over `docs/design-system/regulus-console-v3.2.html`, a partly finished third version that will change again. It is kept as the reference next to v3 and v3.1; the comparison, with an issue for each difference, is in [design-system.md](../../../design-system.md), "Third version (v3.2)". Nothing was built from it in this change; the build is [Web UI: building from v3.2](0558-web-ui-building-from-v3-2.md).

- **New in the file:** a Disks part in the node window (S.M.A.R.T. and statistics), the SSH terminal and file editor drawn, theme cards, a profile with name and email, category chips in Recent activity, a plugin item in the dock.
- **Not taken over:** plugins installed on a node (against #496 and #535; ECO-2), the example data, and the plugin item in the dock until #560 is decided (design v3 says plugins live in Services).
- **Tracking:** #558 (the dashboard follows v3.2 where the hub has the data), #559 (name and email), #560 (a plugin in the dock). Existing issues that v3.2 touches: #497, #516, #514, #515, #532, #534, #533.
