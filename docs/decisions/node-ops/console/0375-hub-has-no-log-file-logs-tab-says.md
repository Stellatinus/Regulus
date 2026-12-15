# The hub has no log file; the Logs tab says where to read it without journald (#375)

- **Status:** decided
- **Issues:** #375
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-8, UX-1
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **The hub has no log file; the Logs tab says where to read it without journald (#375).** The hub writes its log to standard error and leaves it to the supervisor (journald under systemd, `docker logs`, the terminal). A `log.file` setting would need a path, permissions for a file that can hold request details, rotation and a place in the package's purge, to serve a few installs that are not the supported platform. When `journalctl` is not on the machine the console's Logs tab (`journalLogs`, `journalFollow` return `console.ErrNoJournal`) shows a translated note instead of the raw error. Revisit if a supported platform ever has no journald.
