# The hub's other answers carry a code and arguments (#354)

- **Status:** decided
- **Issues:** #354
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-1, UPD-4, ARCH-6
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **The hub's other answers carry a code and arguments (#354).** Input errors (username, password, role, policy), the fleet's name and lifetime errors, the update settings and every update, rollout and agent-listener refusal now answer `{error, code, args}`; the dashboard shows `hub.error.<code>` with `args` as its parameters (`{min}`, `{max}`, `{detail}`), so a text such as "the new password must be 12 to 128 characters" follows the page's language. `update_upstream` and `listener_blocked` end with the hub's English reason as `{detail}`. An error carries its own code through two methods, `Code()` and `Args()` (`auth.inputError`, `fleet.NameError`, update's `settingsError`), which `writeFail` and `writeJSONErr` read, so a new validation adds one line at the place that raises it. `TestEveryErrorCodeHasAText` fails when a code of `auth.ErrorCodes()` or of the hub has no text in either catalog or is missing from `HUB_ERROR_CODES` in `api.ts`; `TestErrorCodesInSourceAreListed` fails when a handler writes a code that is not in the list. 400s of the metrics endpoints (`since`, `step`, `limit`: query parameters a script sends, never the dashboard) stay plain English.
