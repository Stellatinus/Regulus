# Web UI: the machine room direction (#91)

- **Status:** partly superseded
- **Superseded by:** [Web UI: design system v3](2026-11-25-web-ui-design-system-v3.md) for the look, the navigation and the fonts; [Dashboard as V4](0819-dashboard-as-v4-bento-cards-picker-no-drag.md) for the Move up and Move down buttons of small screens
- **Issues:** #91
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-4, SEC-13, SEC-11, UX-6, UX-7
- **Contradicts:** ARCH-9, the theme and the language are kept in the browser, not in the hub database (no issue yet; #474 is the design of settings kept on the hub)
- **Moved from:** `docs/decisions.md`, "Web UI: the machine room direction (#91)" (#990)

The maintainer chose the "machine room" drafts on 2026-11-19 (only `design-drafts/machine-room-v2.html` counts). This pull request rebuilds the existing pages in that look; it adds no page.

- **No component library** (applies UX-4). The pieces the issue lists (badge, confirmation, row menu, chips, command box, notices, cards on narrow screens) are a few small components in `dashboard/src/components/` and classes in `styles.css`. A library would bring its own look and more code to review, for about ten components.
- **Fonts are bundled** (`@fontsource-variable/archivo`, `@fontsource/ibm-plex-mono`, about 180 KB of woff2 in the binary) because the CSP (#201) is `default-src 'self'` (SEC-11); loading them from Google would also tell a third party who opens the dashboard (SEC-13). *Archivo and IBM Plex Mono were replaced by Inter and JetBrains Mono in design v3.*
- **Theme and language are saved in the browser** (`regulus.theme`, `regulus.language`; "System" and "Browser language" remove the saved value). Saving them per user on the hub is possible later; nothing else needs it now.
- **Navigation:** a sidebar with two sections, a drawer below 52rem. **Rejected:** a bottom bar (four items today, more with plugins). *Superseded on 2026-11-25 by design system v3: the notch and the dock (see "Web UI: design system v3").*
- **Small screens:** one column below 40rem, two up to 1024 px, in the saved order, with Move up and Move down instead of dragging (touch and keyboard; UX-6). *The Move buttons were removed with V4's fixed bento grid (#819).* The saved layout is the wide one; moving swaps two widgets' positions.
- **Confirmations in place** (UX-7) instead of `window.confirm`: they say what happens, can be styled and translated, and can be tested.
- **Not built:** the isometric room, the alert pins and the load wall of the draft. They need the physical location of nodes and an alert model, which need their own design issues (`design-drafts/README.md`). The "custom build" badge and the solar-system idea in the issue's comments are not part of this.
