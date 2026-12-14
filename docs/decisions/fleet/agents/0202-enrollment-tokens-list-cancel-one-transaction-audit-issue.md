# Enrollment tokens: list, cancel, and one transaction (audit issue #202)

- **Status:** decided
- **Issues:** #202
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-5, SEC-6, UPD-5
- **Moved from:** `docs/decisions.md`, "Enrollment tokens: list, cancel, and one transaction (audit issue #202)" (#990)

A token could not be listed or cancelled, and `Enroll` deleted it before signing the certificate and inserting the agent, so a malformed request or a database failure burned it. Now `Enroll` reads the token, signs, and then deletes the token and inserts the agent in one transaction; the delete must affect exactly one row, so two requests with the same token cannot both enroll (the loser signed a certificate that nobody receives). A token is named in the API by the first 16 hex digits of its hash: no migration (a rollback of the hub after a migration is the hard case, see the update decisions), and the prefix cannot be turned back into the token. The lifetime is an optional `ttl` in the creation request (1 minute to 7 days, default one hour), not a hub setting, because it depends on how the admin will hand the token out. Not done: a lifetime field in the dashboard form (the API has it). Done since: the **Add a server** form has a lifetime choice of 15 minutes, 1 hour, 24 hours or 7 days (`dashboard/src/nodes/AddServer.tsx`).
