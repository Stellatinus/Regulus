# Setting errors carry a code (#318)

- **Status:** decided
- **Issues:** #318
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-1, ARCH-7
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Setting errors carry a code (#318).** `config.Normalize`, `SetFile` and `SetFileForce` return a `*config.SettingError`: a stable code (`config.ErrorCode`, such as `port` or `choice`), its arguments and, for file errors, the underlying error. `Error()` is the English text, prefixed with the key, which `regulus config set` prints as before (CLI, English). The console maps the code to a template of its own table (`SettingErrors`, English and Italian), so the Settings tab shows the reason in the console language; a test fails when a code has no template, or a template has a different number of verbs than the code has arguments. What stays English inside a translated sentence: the operating system's reason when the file cannot be read or written, and the reason `Config.Validate` gives for a file that was already invalid elsewhere (the one way a valid value breaks a valid file, PostgreSQL without a host, has its own code). The console's texts differ from the CLI's where the CLI's would be wrong there (the data directory refusal points to `regulus config set ... --force` instead of "repeat the command with --force").
