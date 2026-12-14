# Sign-in errors in the user's language (audit issue #311)

- **Status:** decided
- **Issues:** #311
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #1002
- **Moved from:** `docs/decisions.md`, "Sign-in errors in the user's language (audit issue #311)" (#990)

The sign-in, code and setup forms (`useSubmit` in `dashboard/src/AuthGate.tsx`) map the status of the answer to catalog keys (`auth.error.*`) instead of showing the hub's English text: 401 is wrong credentials, or at the code step a wrong code or an expired sign-in; 403 and 409 on setup are a wrong token and a setup already done; 429 says how many minutes to wait, rounded up from `Retry-After` (which `ApiError.retryAfter` now carries, seconds or an HTTP date); 503 makes the form try again by itself after `Retry-After` seconds (5 when absent), at most three times, with a note meanwhile. The hub's text stays only as the fallback (a 400 on input the hub refused, such as a password that is too short). To tell a wrong code from an expired sign-in without reading English, the 401 of `/api/auth/login/two-factor` now carries `code: invalid_code` or `code: login_expired`; a client that ignores the code sees no change. Checked by tests with a fake `fetch` and fake timers, not in a real browser.
