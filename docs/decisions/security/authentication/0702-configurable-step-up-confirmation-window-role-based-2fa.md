# Configurable step-up confirmation window and role-based 2FA policy (#702)

- **Status:** decided
- **Issues:** #702
- **Date:** 2026-12-11 (first in git history)
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "Configurable step-up confirmation window and role-based 2FA policy (#702)" (#990)

- **Administrator ceiling + user choice in the dialog.** `StepUpWindow` (5 minutes) remains the default so an upgrade from a previous version does not change behaviour until an administrator raises it. In **Admin → Security** (`#/users/security`, moved out of the Accounts tab into its own tab), an administrator configures `step_up_max_seconds` (`60`..`43200`, or `0` for until sign-out; persisted in `settings`, audited as `step_up_window_changed`). Each session stores `reauth_until` (migration `0032_session_reauth_until.sql`, NULL falling back to `reauth_at + 5m`). In `StepUp.tsx`, whenever the ceiling is above 5 minutes (or `0`), the user picks how long to stay confirmed up to the ceiling; the server caps any higher request and immediately enforces a lower ceiling if an admin tightens it. Every `reauthenticated` audit entry records the chosen duration.
- **Live terminal reconnects do not re-prompt.** While a browser session holds a live terminal on a node (or within a 2-minute reconnect grace window after a drop, cleared on session revocation), requesting a new terminal ticket for that node skips `RequireStepUp`. API tokens never bypass step-up.
- **Role-based two-factor requirement.** `two_factor_policy` adds `"roles"` alongside the backwards-compatible `"off"`, `"admins"` and `"all"`, with `two_factor_roles` storing the list of required role names (built-in or custom roles from `#/users/roles`). In **Admin → Security**, the administrator ticks individual roles (or uses *Require for all* / *Optional for all*).
