# API tokens: rename, note, rotate and revoke all (#780, 2026-12-10)

- **Status:** partly done
- **Issues:** #780
- **Date:** 2026-12-10
- **Principles:** SEC-5, SEC-12, UPD-5
- **Moved from:** `docs/decisions.md`, "API tokens: rename, note, rotate and revoke all (#780, 2026-12-10)" (#990)

- **A note is a column, not a separate table.** `api_tokens.note` (migration 0030, default empty) holds up to 200 characters; rename and note go through `PATCH /api/tokens/{id}` and are audited as `api_token_changed` with the list of fields that changed.
- **Rotation keeps the old token alive for the grace period.** `POST /api/tokens/{id}/rotate` makes a new token with the same name, note, permissions and life, and moves the old token's expiry to `now + grace` (24 hours by default, capped at 7 days and never past its original end). The old token is not revoked, so a program can move over without a gap; the audit log records `api_token_rotated` with both prefixes. Rotating a token that never expires needs `tokens.manage`, like making one.
- **Revoke all** is one statement: `POST /api/users/{username}/tokens/revoke` (needs `tokens.manage`) sets `revoked_at` on every token of the account that is not revoked yet and returns how many.
- **Activity link.** Recent activity reads an initial search from the URL (`#/users/activity?q=...`), so a token's row links to its own entries.
- **Not done in this change:** the `token_expiring` alert (needs the token list in the alerts snapshot and a recipient), the count of requests today in the list, and the admin-side "revoke all" button in the Users page. They were tracked as gaps in the old single `docs/decisions.md`; `dashboard/src/api.ts` has `revokeAllTokens`, but no page calls it yet.
