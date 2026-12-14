# `cmd/regulus` texts are CLI, English only (#191)

- **Status:** decided
- **Issues:** #191
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #1002
- **Moved from:** `docs/decisions.md`, "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **`cmd/regulus` texts are CLI, English only (#191).** What the command prints itself, the usage and flag help, the `regulus: …` errors, the notes on standard error after `config set`, and the reason the console did not open, is the command-line interface, not the GUI, so the language rule keeps it in English: one text to search for in issues and logs, and the same as the errors that come from Go and `internal/config`, which have no translation. The reports meant for people that the commands print on standard output, the text of `regulus status` and of `regulus config list`, come from `internal/console` and follow the locale.
