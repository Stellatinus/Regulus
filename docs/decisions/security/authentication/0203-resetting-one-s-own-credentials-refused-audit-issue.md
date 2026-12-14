# Resetting one's own credentials is refused (audit issue #203)

- **Status:** decided
- **Issues:** #203
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-4, SEC-5
- **Moved from:** `docs/decisions.md`, "Resetting one's own credentials is refused (audit issue #203)" (#990)

`CreateReset` and `ResetTwoFactor` refuse the caller's own account (`403`). Both used `mayManage`, which lets a user manage themselves, so a stolen admin session could make its own reset link or strip its own second factor without the password the normal flows ask for. We chose to refuse rather than to ask for password and code in these paths, because the normal flows already exist (`ChangePassword`, `DisableTwoFactor`), the dashboard already disables these buttons for oneself, and an admin who lost everything has `regulus hub reset-admin` on the machine (it does not go through these two methods). A stolen session could still create another admin; step-up re-authentication ([#279](0279-step-up-re-authentication-sensitive-actions-audit-issue.md)) now asks for the password again for that and the other sensitive actions.
