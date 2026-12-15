# Language: English only, GUI in English and Italian

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-1, ARCH-7
- **Moved from:** `docs/decisions.md`, "Language: English only, GUI in English and Italian" (#990)

Decided by the maintainer on 2026-10-29 (#120); the rule itself is now UX-1 (commits, comments and pull requests are among the English-only texts). The Italian sections that used to follow the English text in the README, `CONTRIBUTING.md`, `SECURITY.md`, `docs/decisions.md` and [plugins](../../../plugins/README.md) were removed: one source of truth, no double maintenance, no drift (ARCH-7). The Italian text stays in git history. Issues opened before this decision stay bilingual. The GUI texts come from catalogs: the dashboard's `dashboard/src/i18n/messages/` and the console's `internal/console/strings.go` and `strings_it.go` (#125, #191; see CONTRIBUTING.md). The Italian is a draft that the maintainer has not reviewed yet.
