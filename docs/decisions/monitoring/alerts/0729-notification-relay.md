# Apps and nodes publish notifications through the hub (#729)

- **Status:** decided
- **Issues:** #729, #731, #261
- **Date:** 2026-12-25
- **Principles:** SEC-1, SEC-3, SEC-6, SEC-12, ENG-6, UPD-2, ARCH-6

An app or a node asks the hub to notify and never holds a channel token. The app's door is the notification call of the app API ([#731](../../ecosystem/apps/0731-app-hub-channel-and-automatic-ntfy-setup.md)); a node's is `AgentService.PublishNotification`, where the node is who its certificate says and nothing in the request can name another (SEC-3).

- **The permission is the channel's.** A new kind of event, `relay`, that a channel takes only when an administrator turns it on (SEC-1, UPD-4), through the same channels API, step-up and audit as the others.
- **Bounds (ENG-6, SEC-12).** A rate and a size limit per source; relayed messages fill at most half of the delivery queue; drops and failed deliveries are audited at most once a minute, so a source cannot push the rest out of the audit log. The content is never logged or audited.
- **Never accepted for nothing (UX-2).** With no channel that takes it, or no room, the caller is told.
- **Not built:** a stored allow-list of channels per source (ECO-4, agreed for apps in #731) and a permission per source. The relay has the hooks, nothing sets them. Until then a `relay` channel takes every app and node.
- **An existing installation** needs nothing beyond the update: no new file, unit or table. An older hub answers `UNIMPLEMENTED` to the call and an older agent never makes it (UPD-2).
