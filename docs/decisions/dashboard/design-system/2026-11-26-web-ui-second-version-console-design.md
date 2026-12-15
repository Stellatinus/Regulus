# Web UI: the second version of the console design (2026-11-26)

- **Status:** partly superseded
- **Superseded by:** [Settings against design V4](2026-12-08-settings-against-design-v4-draw-what-missing-disable.md) for Settings, which follows V4; [Group updates from the Nodes page](../behaviour/0883-group-updates-from-nodes-page.md) for the per-server part of *Mesh updates*; [The profile of an account](../../security/authentication/0864-profile-account.md) for the name and e-mail that accounts did not have (#864)
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-26
- **Principles:** UX-2, UX-5, ENG-1
- **Moved from:** `docs/decisions.md`, "Web UI: the second version of the console design (2026-11-26)" (#990)

The maintainer sent a second version of the design, `docs/design-system/regulus-console-v3.1.html`. Changes against the first: **Settings moved into the account menu** (the cog is gone), the **live-state text is gone and the *n/m Online* pill is the connection indicator** (orange *Reconnecting…* when the stream is down, red after 60 seconds, as #435), and new screens: Services with a store, Automations with a designer, Admin with Users / Roles / Activity, and Settings with categories.

- **Built where the hub has the data:** the notch, Settings (account and security, appearance and language, the three feature switches, the Updates page as *Mesh updates*), Services (installed plugins), Admin (the three tabs on the existing pages), the automation designer as drafts.
- **Not faked** (UX-2): the store catalogue (nothing would install it), the Network, Database and Metrics fields (the hub reads them from its file; the categories say which key holds what, #483), the user profile fields of the reference (name and e-mail: accounts have a username and a role only), per-user 2FA toggles in the user list. Each has an issue: #474 (switches on the hub), #475 (apps and automations repositories), #476 (designer), #482 (languages), #483 (settings editing).
- **The Admin / Updates change:** Updates left the Admin tabs and is the *Mesh updates* category of Settings, as in the reference. The `#/updates` address still works.
- **Not checked:** against a real hub only through `make browser-test` (every new page loads without a CSP violation or a horizontal scroll on a phone); the screens were looked at with a mocked API.
