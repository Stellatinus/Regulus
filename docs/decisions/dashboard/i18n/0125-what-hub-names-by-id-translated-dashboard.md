# What the hub names by an id is translated in the dashboard (#125)

- **Status:** decided
- **Issues:** #125
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-1, UPD-4
- **Moved from:** `docs/decisions.md`, "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **What the hub names by an id is translated in the dashboard (#125).** The permissions, the three built-in roles and the events of the audit log come from the hub as English text, but each has a stable id, so the dashboard shows them from its catalogs (`users.perm.<id>`, `users.roleDesc.<name>`, `users.event.<event>`, `dashboard/src/hubTexts.ts`). An id without a text, from a newer hub, shows the hub's text (an event: its id with spaces), so a hub can be ahead of the dashboard (UPD-4). A role made by an administrator keeps its own words. A new permission, built-in role or audit event adds its line to `dashboard/src/i18n/messages/users.en.ts` and `users.it.ts`. **Still English** and not covered: see the [#368 entry](0368-detail-audit-entry-messages-helper-rollout-carry-code.md).
