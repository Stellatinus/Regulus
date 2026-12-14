# API tokens: bearer branch, permission intersection and what a token never does (#406)

- **Status:** partly done
- **Issues:** #406
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-5, SEC-1, ENG-6
- **Moved from:** `docs/decisions.md`, "API tokens: bearer branch, permission intersection and what a token never does (#406)" (#990)

The design of #388 (docs/authentication.md) is implemented up to the API. Choices beyond it:

- **Tokens come before the cookie.** `Require` looks for a bearer header first; a request that has one never reads the cookie, so a stolen cookie cannot ride on a token's request and a token's request cannot carry a user's session. This also lets `RequireJSON` skip its same-origin rule for tokens without weakening it for browsers: a browser never adds an `Authorization` header by itself.
- **A token marks the context, and every guard reads the mark.** `RequireStepUp` refuses a token before it looks for a session, `RefuseTokens` guards the live stream, and `Require` itself refuses `/api/account/`. A new route that must stay out of reach of tokens gets one of these, not a list of paths (SEC-1).
- **Permissions in tokens are stored, intersections are computed.** The token keeps the permissions it was made with; each request narrows them to what the role of the owner gives at that moment (`permsOfUser`, the same cache as sessions). `tokens.create` and `tokens.manage` can never be in a token, so a token cannot reach `/api/tokens`.
- **Failed checks and a valid token are limited separately.** A bad token takes one attempt of the address's budget (the counter of failed logins), a good one gives it back (`attempt.succeeded`), and a valid token has its own bucket, kept in memory (a restart gives every token a full burst).
- **Not done:** the Account page (EN/IT), a `[Test]` behind a reverse proxy, pruning of expired and revoked rows, and tokens on the live stream.
- **Done later:** the Account page and the pruning of old rows, by #417 ([the Account page of the API tokens](0417-account-page-api-tokens-pruning-old-rows.md)). Still not done: the `[Test]` behind a reverse proxy, and tokens on the live stream (`GET /api/stream` is behind `RefuseTokens` in `internal/hub/hub.go`).
