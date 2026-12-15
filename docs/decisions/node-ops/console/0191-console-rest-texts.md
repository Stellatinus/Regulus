# Console, the rest of the texts (#191)

- **Status:** decided
- **Issues:** #191
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-1, ARCH-7
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Console, the rest of the texts (#191):** health-check names and details, durations (`3h 12m`, `2g 2h 5m` in Italian), "… ago", the systemd and agent state words, the setting origins and descriptions, and the small literals (`(empty)`, `Problem`, the tab label, the reasons an action is unavailable) come from the table. A health check carries both languages: `Name` and `Detail` stay English for `--json` and `--plain` (whose key is a fixed `check.<key>`, no longer derived from the name), `Title` and `Text` follow the locale; `uptime` and the agents' heartbeat in `--plain`/`--json` stay English the same way. English setting descriptions are not copied into the table: `internal/config` stays their single English source (it also feeds `config list --json`), and the table has only the Italian ones, checked against `config.Keys()` by a test. The help line is built from parts (`HelpMain`, `HelpReset`, `HelpQuit`) instead of cutting an English substring out of it. The parity tests now compare the fmt verbs in order (`%d`, `%s`), and the maps key by key.
