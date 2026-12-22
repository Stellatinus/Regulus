# Settings against design V4: draw what is missing, disable it, say why (2026-12-08)

- **Status:** partly superseded
- **Superseded by:** [The profile of an account](../../security/authentication/0864-profile-account.md) (#864) and [Colour themes: built as the style](0866-colour-themes-built-style-density.md) (#866) for the names, email, picture, themes and density, which are built and no longer drawn disabled
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-12-08
- **Principles:** UX-3, SEC-10, UX-5, UX-2, UPD-8, ARCH-6
- **Moved from:** `docs/decisions.md`, "Settings against design V4: draw what is missing, disable it, say why (2026-12-08)" (#990)

The maintainer asked that Settings follow `regulus-console-v4.html` closely, including the parts the hub cannot do yet (#863).

- **Unbuilt features are drawn, disabled and labelled, never hidden and never faked** (UX-3, UX-2). They are drawn locked and labelled **Alpha** with the reason, which names the issue (since #1020, with the `Availability` component; [the one rule](../../security/web/0621-dashboard-shows-only-what-person-can-use.md)): first name, last name, email and picture (#864, built since), the time zone (#865), the three themes and the density (#866, built since), how often the hub checks for releases (#867), automatic apt and system updates (#868). Nothing is kept in the browser to look as if it worked, except what already was (the theme mode and the language).
- **What exists and V4 does not draw keeps working and is flagged "To redesign"** (API tokens, Plugins/apps/automations, Security, Notifications, Backup, Lab), so the redesign list is on screen and not only in an issue.
- **Sessions are real.** The maintainer expected the list of other sessions to be missing; the hub already lists and ends them, so the card shows them.
- **Two-factor is a switch**, as in V4, in front of the existing password and code steps. When the hub requires it, the switch is disabled and says why.
- **Automatic apt and system updates are a hub feature, not an automation** (the maintainer's call: an automation could conflict with it or hide a bug). Until the design of #868 is agreed the cards are drawn only. The proposal on the table: security packages first, a delay before applying, the maintenance window and the user's time zone, a restart never done by Regulus (UPD-8).
- **The host check moved** from the Updates page to its own category, *Installation check*, in Regulus system.
