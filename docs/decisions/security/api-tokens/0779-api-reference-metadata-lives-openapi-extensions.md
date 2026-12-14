# API reference metadata lives in OpenAPI extensions (#779)

- **Status:** decided
- **Issues:** #779
- **Date:** 2026-12-10 (first in git history)
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "API reference metadata lives in OpenAPI extensions (#779)" (#990)

- **`x-regulus-permission`, `x-regulus-step-up` and `x-regulus-tokens` on every operation.** The hub already serves `GET /api/openapi.yaml`; rather than inventing a second file, the permission a route checks, whether it needs a recent proof of the password, and whether an API token may call it are written on the operation itself as OpenAPI extensions (`x-regulus-permission` is the list of permissions, empty when none; `x-regulus-step-up` and `x-regulus-tokens` are booleans). Standard `security` scopes were not used, because they describe authentication schemes and would not say which Regulus permission applies or whether a token is refused; the dashboard reads the same file. `docs/decisions.md` is the only place the choice is recorded, as asked by the issue.
