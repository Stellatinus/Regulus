# Desktop client: which machines may use it (#266)

- **Status:** decided
- **Issues:** #266, #265
- **Date:** 2026-12-14
- **Principles:** SEC-4, SEC-1, ENG-6
- **Recorded from:** the maintainer's decision in a comment on #266 (2026-12-14). Nothing is implemented.

The proposal of #266 was approved.

- **Approval of a new machine:** the client shows a short code and an administrator approves it explicitly in the dashboard (SEC-4).
- **A cloned identity** (the same device identity active from two machines): the hub suspends or revokes the certificate at once, closes the active sessions and raises an alert.
- **How many and for how long:** configurable per role or user, with a maximum cap and expiry after inactivity (ENG-6).
