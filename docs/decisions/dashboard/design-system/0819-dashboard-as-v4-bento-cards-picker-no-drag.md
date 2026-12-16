# Dashboard as V4: bento cards and a picker, no drag and resize (#819, stacked PR 3/3)

- **Status:** partly superseded
- **Superseded by:** [Dashboard: move a card earlier or later](../behaviour/0875-dashboard-move-card-earlier-later.md) for the order (no drag and no resize stay)
- **Issues:** #819
- **Date:** 2026-12-08 (first in git history)
- **Principles:** UX-5, UX-6, UPD-4, ENG-1, ENG-7
- **Moved from:** `docs/decisions.md`, "Dashboard as V4: bento cards and a picker, no drag and resize (#819, stacked PR 3/3)" (#990)

The dashboard follows design V4: a welcome head, a bento grid with fixed units and a **Customize** window with a switch for each widget, grouped by app. The previous drag, resize and per-card Move buttons were removed together with `react-grid-layout`, because V4 has no such editing (UX-5) and the fixed grid keeps the page coherent on every width. The stored layout format (`/api/layout`, version 1) is unchanged; `x`, `y`, `w`, `h` are still saved, `w` and `h` only choose the card's size class and the order (`orderOf`) the position. Not built: the Applications quick-launch widget, app widgets and the app settings modal of V4 (the apps do not publish widgets yet), a "Mesh health" KPI widget. Nothing was looked at in a browser: the CSS follows V4's values and is unchecked by eye.
