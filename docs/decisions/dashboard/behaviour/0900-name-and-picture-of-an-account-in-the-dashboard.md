# The name and picture of an account in the menu and in Admin (#900)

- **Status:** decided
- **Issues:** #900, #864
- **Date:** 2026-12-15
- **Principles:** UX-3, UX-4, UX-1, SEC-4, SEC-10, SEC-12, SEC-13, ARCH-6

The profile of #864 (first name, last name, email, picture) is now shown where a person is named.

- **The username stays the handle.** The account menu and the avatar of the notch show the name and the picture, with `@username` under the name; an account with no name shows the username alone. The audit log, the links and every `aria-label` that names a target keep the username (SEC-12: the audit records who and what, not a display name).
- **Read where the hub keeps it, one account at a time.** The names and the email are not in `/api/auth/me` nor in `GET /api/users` on purpose (#864: no caller reads a colleague's address by accident), so the Accounts table reads each profile from `GET /api/users/{username}/profile` and the menu reads the own one. `profiles.ts` keeps them for the session so the menu, the table and the dialog agree, and drops them at sign-out. A profile that cannot be read is shown as the username alone (UX-2: never faked).
- **Only for `users.manage`** (UX-3, SEC-10): the Accounts table is theirs, so the email column needs no extra rule; the hub refuses the routes to anyone else regardless of what is drawn.
- **Edit profile** for another account is one dialog (`Dialog`, `Field`, `Input`, `Button`): it sends only the fields that changed, so the audit log names only those fields; the hub asks for a recent proof of the password and the shared step-up opens (SEC-4); the hub's own message is shown in the page's language. *Remove picture* is a button of the same dialog. The form does not validate the address in the browser (`noValidate`): the hub is the validator and answers in the page's language (ARCH-6).
- **Components first (UX-4).** The small round picture is the `sm` size of `Avatar`, not a new component; the Accounts column is a small component of the users folder that uses it.

**Not verified in a browser.** Tests: `profiles.test.tsx`.
