# Notification channels take a new kind of event, automations (#1171)

- **Status:** decided
- **Issues:** #1171, #1168
- **Date:** 2026-12-16
- **Principles:** ARCH-6, SEC-1, SEC-12, SEC-13, UPD-2, UPD-4

The `notify` action of an automation (runtime #1168, not built yet) must reach people through the channels the administrator configured, not through a path of its own (ARCH-6). A channel lists the kinds of event it takes; this adds `automations` to the one that exists (`alerts`).

- **Add-only and off by default.** `automations` is a new value in the channel's `events` list. A channel made without saying is still `alerts` only (`POST /api/alerts/channels`), and no stored channel gets it by itself: an administrator ticks it in the form or sends `events` in the API (SEC-1, UPD-4). The list is already stored as text in the same column, so there is no migration and a channel stored by an older hub is read as it was (UPD-2).
- **One delivery code.** `notify.AutomationMessage` builds the message and `Dispatcher.SendAutomation(automation, detail)` is the entry point the `notify` action will call; it goes through the same queue, retries, transports and `Takes` filter as an alert. Email and ntfy get the detail in the text (English and Italian frame, the author's own `detail` untranslated); a webhook gets it in `data.detail` with `kind` `automation.notify`.
- **The detail is not logged and not audited (SEC-12).** The text is the author's own words and may hold anything: nothing in `internal/notify` writes it to a log, and a delivery that gave up reports only the channel, its kind and the attempts to the hub's audit event (`alert_delivery_failed`), as for alerts. A test checks the log of a failed delivery.
- **A minimal channel shows no detail (SEC-13).** An ntfy channel in minimal mode already replaces every message but a test by "something needs your attention", so neither the detail nor the name of the automation reaches the server. Email and webhook channels have no minimal mode and carry the text.
- **Rejected:** a separate channel list for automations (a second place to configure where information goes, ARCH-6); turning `automations` on for existing channels at the update (a channel would start to carry text nobody chose to send there, SEC-1).
- **An existing installation** needs nothing: the update replaces the executable, the stored `events` of its channels stay `alerts`, and the new kind is offered in the form and the API at the first start (`docs/updates.md`, "Bringing an installation up to date": nothing to bring). An older hub that reads a channel with `automations` in its list (a rollback) refuses to save it until the kind is removed: it does not deliver to it by mistake.
- **Not verified** on a real machine (mail server, receiver, phone); the `notify` action itself is not built (#1168), so nothing calls `SendAutomation` yet.
