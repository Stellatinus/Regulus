# Phone scenarios in the browser test, and what they found (#637)

- **Status:** decided
- **Issues:** #637
- **Date:** 2026-12-01 (first in git history)
- **Principles:** to be filled in by #992
- **Moved from:** `docs/decisions.md`, "Phone scenarios in the browser test, and what they found (#637)" (#990)

`scripts/browser-test/dashboard.test.mjs` has the phone checks of #617, #619 and #611 against the real hub (360x640 and 780x360, English and Italian, dark and light), so CI sees a layout that breaks. Two real defects came out and were fixed in the same change: the compact list stacked its rows between 681 and 960 px (the rule `.server-row { grid-template-columns: 1fr }` at 960 px is gone, the five-column row stays until the one-line flex layout of 680 px), and the minifier dropped the unprefixed `backdrop-filter` when `-webkit-backdrop-filter` was written next to it (the stylesheets write only the unprefixed one now). The Italian scenarios sign in in English and then choose the language (the sign-in form is in the browser's language). Screenshots are still not compared: that is the `[Test]` for the visual batch.
