# Roadmap: phases and milestones

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-1
- **Moved from:** `docs/decisions.md`, "Roadmap: phases and milestones" (#990)

The README describes four **phases**; the work is tracked in eight **milestones**, M1 to M8, and in **Backlog**. Issue titles still carry the phase they were first written for (`[Phase 1]`, …), so a title and a milestone can disagree: the milestone is what counts.

| Milestone | Content | Phase |
|---|---|---|
| M1 | Foundations: skeleton, hub core, agent-hub contract, CI, release workflow (closed) | 1 |
| M2 | Hub with built-in agent and dashboard: authentication, users, widgets, Ubuntu packaging | 1 |
| M3 | Remote agents: enrollment, multi-server dashboard, agent installer | 2 |
| M4 | Separate hub and agent, protocol versioning | 3 |
| M5 | Update system | 3 |
| M6 | Plugins | 4 |
| M7 | System verification: three `[Test]` issues (standard, advanced, complete) per system and architecture, and the list of [verified systems](../../../verified-systems.md); run on stable major releases only (ENG-1) | — |
| M8 | New repositories: the split of what does not belong in this repository, **Regulus Companion** (the client apps) and, if the maintainer decides, a repository for widgets; one-off, created on 2026-12-15 (epic #1175, task #1179). The principles are amended first (GOV-2) | — |
| Backlog | Work kept for later, with no release planned yet: for example the agent hard reset (#978). An issue whose title says `[Future]` is not necessarily here: #113 is in M4 | — |

Some issues were moved after they were written, so their title names an earlier phase:

- **Two-factor authentication (#49) in M3**: it should exist before one dashboard manages several servers.
- **Passkeys (#50) in M4**: WebAuthn needs HTTPS and a public domain (`public_url`), which come with the separate hub.
- **User management (#48) and credential reset (#51) in M2**: without a reset, an administrator who is locked out cannot get back in.
- **Roles (#61) and the terminal console (#52) in M3**; **privileged actions (#60) and server inventory (#62) in M4**; **AI Support (#63) in M6**.

Third-party plugins (regulus-plugins#3) have no milestone: they come after the plugin system is stable.

The milestones and their state were read from GitHub on 2026-12-15 (the milestone numbered 8 is Backlog, with no description there; M8 is numbered 10). When a milestone is added, renamed or closed, update this table in the same pull request: AGENTS.md sends agents here to choose the milestone of a new issue.
