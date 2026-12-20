# ntfy moved out of the core into a `notify.channel@1` plugin (#1047)

- **Status:** decided
- **Issues:** #1047, #724, #718, #1232, Stellatinus/Regulus-Plugins#77
- **Date:** 2026-12-14 (maintainer decision on #724; recorded in #1047)
- **Principles:** ECO-8, SEC-6, SEC-7, UPD-1, UPD-6
- **Supersedes:** [0724-notifications-ntfy-as-kind-channel-private-by-construction.md](0724-notifications-ntfy-as-kind-channel-private-by-construction.md) (core `ntfy` channel kind and plain-text fallback)

On 2026-12-14 the maintainer rejected keeping ntfy inside `internal/notify` (#724) and decided that ntfy belongs in a plugin (`ECO-8`):

- **A `notify.channel@1` plugin (#718).** ntfy is moved out of the core (`internal/notify`, channel kind `ntfy`) into a `notify.channel@1` plugin in `Regulus-Plugins` (Stellatinus/Regulus-Plugins#77) that talks to the ntfy server directly.
- **End-to-end encryption only.** There is no plain-text fallback: messages sent through the ntfy plugin are end-to-end encrypted (`SEC-6`, `SEC-7`).
- **Update path for existing installations (`UPD-1`, `UPD-6`).** Removing the core `ntfy` kind (#1232) must never silently drop an existing installation's configured `ntfy` channel: the upgrade keeps the channel configuration and migrates it to the plugin or marks it as needing the ntfy plugin.
- **Not built yet:** the plugin (Stellatinus/Regulus-Plugins#77) and the core removal / migration (#1232) are open implementation issues.
