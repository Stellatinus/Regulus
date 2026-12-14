# The profile of an account (#864, 2026-12-09)

- **Status:** partly done
- **Issues:** #864
- **Date:** 2026-12-09
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "The profile of an account (#864, 2026-12-09)" (#990)

- **Done, with choices to confirm:** first name and last name as two fields (not one `display_name` as the #559 proposal said), email (contact only, changed with step-up), a PNG or JPEG picture of at most 256 KiB, kept in a new table `user_profiles` so the login table is untouched (expand-only migration 0026). A person sets their own picture; `users.manage` can change names and email and **remove** a picture, never set one. Audit records the field names, never values. Full list in `docs/authentication.md`, "User profile". **Not done:** names and picture in the account menu and the Accounts table, and the Admin screen to edit another account's profile (the API exists).
