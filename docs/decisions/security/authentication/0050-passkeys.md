# Passkeys (#50)

- **Status:** decided
- **Issues:** #50
- **Date:** 2026-12-10 (first in git history)
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "Passkeys (#50)" (#990)

- **`public_url` is a configuration setting, not a dashboard one.** Passkeys need a relying party (a host and one origin), and it must be the address the browser sees; it is read at start and changed from the console or the file. It is not a dashboard setting because a wrong value turns every passkey off at once and would need its own step-up and audit trail; the console already edits it.
- **A passkey counts as a recent proof of the password.** A successful sign-in with user verification is stronger than typing the password, so it sets `reauth_at` like a login and the step-up dialog is not shown right after it. Adding and removing a passkey still needs the step-up, so a stolen session cannot add a credential of its own.
- **The admins policy does not remove the password of an admin without a passkey.** That admin would be locked out before they could add one; the Account page asks for a passkey and the password stops working for that account as soon as it has one. There is no policy that requires a passkey from everyone, because the planning left it to administrators.
- **A reset removes the passkeys.** Both the reset link and `reset-admin` delete them: otherwise a passkey registered with a stolen session would survive a password reset. The cost is that a user who forgot the password registers them again. `reset-admin` also removes the second factor, as before.
- **The ceremony lives in the database** (table `passkey_ceremonies`, five minutes, used once) rather than in memory: a restart or a failover of the hub does not lose a sign-in in progress, and two hubs of a redundant pair share it.
- **A sign counter that does not advance is refused.** The library marks it, the hub refuses the sign-in, logs a warning and records `passkey_clone_detected`; authenticators that always report zero are not refused, as the specification says.
