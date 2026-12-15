# GUI translations: dashboard mechanism (#125)

- **Status:** decided
- **Issues:** #125
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-1, ENG-7
- **Contradicts:** ARCH-9, the language is kept in the browser, not in the hub database (#1054; #474 is the design of settings kept on the hub)
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **No library** (ENG-7): two typed catalogs (`dashboard/src/i18n/en.ts` is the source, `it.ts` is `Record<keyof en, string>`), so a missing Italian text is a compile error, plus a test for extra keys, empty texts and placeholder mismatches. Keys are stable dotted names, not the English text. No plural machinery (two keys where a count matters); dates and numbers through `Intl`. *Today* the texts live in one file per area, `dashboard/src/i18n/messages/<area>.en.ts` and `<area>.it.ts` (14 areas, each Italian file typed on the keys of its English one), and `en.ts` and `it.ts` only gather them (`it.ts` is `Record<MessageKey, string>`), so pull requests that migrate different pages do not touch the same file.
- **Language:** the saved choice (`localStorage`, `regulus.language`), else the browser's (`it*` is Italian), else English; a switch in the header; `<html lang>` follows. Components work without the provider (the detected language), which keeps small tests simple.
- **Console:** one `strs` table per language in `internal/console/strings.go`, chosen once at start by `UseLocale` from the first set of `LC_ALL`, `LC_MESSAGES` and `LANG` (C-library order); machine formats (`--plain`, `--json`) are never translated (UX-1). Texts shown after an action became table fields (templates with `%s`).
- **Migration** is one pull request per page group; the first slice moved the header, the navigation and the database banner. The console gets an Italian table and a test in a later pull request: *done*, the table is `it` in `internal/console/strings_it.go`, with `internal/console/strings_test.go`. Still open: who reviews the Italian wording (a first draft was written by the assistant), and a per-user language setting stored on the hub.
