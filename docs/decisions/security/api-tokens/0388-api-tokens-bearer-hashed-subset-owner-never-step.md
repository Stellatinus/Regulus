# API tokens: bearer, hashed, a subset of the owner, never step-up (#388)

- **Status:** decided
- **Issues:** #388
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **API tokens: bearer, hashed, a subset of the owner, never step-up (#388).** `rgt_` plus 32 random bytes, shown once, stored as SHA-256; sent only in the `Authorization` header; effective permissions are the token's list intersected with the owner's current ones, read-only by default; a route that asks for step-up refuses every token, so accounts, roles, enrollment, revocation and updates stay with a person and a second factor; `tokens.create` and `tokens.manage` are new permissions; audit of creation, revocation and every changing request; rate limits per address on failures and per token on use. Design in `docs/authentication.md`.
