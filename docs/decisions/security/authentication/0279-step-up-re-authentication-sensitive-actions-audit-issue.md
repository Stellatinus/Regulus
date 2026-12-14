# Step-up re-authentication for sensitive actions (audit issue #279)

- **Status:** decided
- **Issues:** #279
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "Step-up re-authentication for sensitive actions (audit issue #279)" (#990)

Follow-up of #203: a stolen admin session could still create another admin, hand out permissions, enroll a machine of its own or install an update. Those actions (the table in [Authentication](../../../authentication.md)) now need a proof of the password, and of the second factor when on, no older than **5 minutes**. Choices:

- **A recent proof kept on the session, not the password in every request.** One dialog covers a short series of changes (create a user, then set the role), and the API of each action stays as it was. The proof is a column of `sessions` (`reauth_at`, migration 0014), not memory, so it survives a restart and will be shared by redundant hubs (#103); a session from before the migration has none and is asked once.
- **A login counts as a proof**: the person just typed the password and the code. So an admin who signs in and acts at once is not asked twice. The cost: a cookie stolen within 5 minutes of a login works without asking, which the window accepts.
- **The answer is `403` with `code: reauth_required`**, not `401`: `401` means "no session" and sends the dashboard to the login page. The dashboard handles the code in one place (the API client) and repeats the request once after the dialog, so no page needed its own handling.
- **Checked after the permission**, so a viewer is refused, not asked for a password.
- **A recovery code is accepted** instead of the app code, like the other checks of a logged-in user, and is used up.
- **Which actions:** the ones that give a lasting way in, change what others may do, or install software as root; also revoking an agent, which is destructive and was named in the issue. Renaming, cancelling a token, checking and downloading updates and stopping a rollout are not: they give nothing lasting. The own account already asks (password change, two-factor off).
- **Not verified in a browser.** Go tests cover each endpoint without and with a proof, password and code, a recovery code, the limit; dashboard tests cover the dialog and the retry with a mocked API.
