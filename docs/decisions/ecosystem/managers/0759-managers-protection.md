# Protection: security posture and protection managers (#759)

- **Status:** decided (design only: nothing here is built), with the open points below
- **Issues:** #759, #762 to #773, #771, #721, #287, #290, #298
- **Date:** 2026-12-16 (the maintainer decided the direction on 2026-12-06 and approved the answers on 2026-12-14)
- **Principles:** ARCH-3, ARCH-4, ARCH-7, ECO-2, ECO-3, ECO-6, ECO-8, SEC-2, UPD-1, UPD-2, UX-2, ENG-1
- **Contradicts:** ECO-6 and ECO-8, in part: the posture checks, the findings and the page are decided as core work while [#721](../../node-ops/inventory/0721-security-collectors-for-security-posture.md) names Security Posture a plugin; see "Open: where the posture lives". The maintainer is asked; no issue has been written for it yet.

Regulus has no single place that answers "are my servers safe, and what should I do about it?". The pieces exist apart (listening ports, #282; the firewall, #290; system updates, #298; alerts, #386). **Protection** ties them into one view. It is the name of a **page and a function**, not a component ([glossary](../../../glossary.md)): the Protection page of the dashboard and `regulus protection` of the console.

## What the maintainer decided

1. **Core managers, not an app and not a plugin** (2026-12-06; the plugin variant is only to be evaluated later, [#773](https://github.com/Stellatinus/Regulus/issues/773), Backlog, not planned).
   - **Not an app (ECO-3, ECO-6).** An app is a container and never touches the host; a container cannot scan or harden the server it runs on.
   - **Core managers.** Observing is a collector of the agent on every node, the hub's own server included; changing state is a closed list of named operations run by the unified root helper, with the levels of [the model of managers](0287-managers-model.md) (ARCH-3, ARCH-4). Regulus writes no tool of its own: the backends are fail2ban (CrowdSec later), ClamAV, AIDE and Lynis.
2. **Five managers** ([the table](../../../managers-and-apps.md#protection-759)): posture, intrusion prevention, malware scan, file integrity, hardening audit. The firewall (#290) and system updates (#298) stay their own managers; Protection **reads** them.
3. **The answers of 2026-12-14** (the proposals of #759, approved):
   - **Backends are detected, not installed**, in the first version. The page shows "not installed" and how to install it (`apt install ...`). Installing is a change outside the executable: it is a later operation of its own, through the root helper and the system updates manager.
   - **Severity first, the score derived.** The page lists findings with a severity; a number, if shown, comes from them and always comes with its reasons. A fact that was not reported is "not reported", never ok and never zero (UX-2).
   - **Malware scan: named paths only** (shares, uploads, app volumes), never the whole disk by default. App volumes are paths on the host; nothing is scanned inside a container in this version.
4. **Rules applied from #287, not repeated:** observe first (operations start at level 0); one active backend per manager per server (`backend_changed` blocks changes until an administrator confirms); every change is a named operation with validated arguments, never a shell; off until an administrator turns it on for a server, and Regulus installs and starts nothing on its own; quiet by default (a finding is shown, an alert fires only for a condition an administrator enabled); every string in English and Italian.
5. **Milestone M6**, after the model of managers, the root helper (#60) and the firewall and updates managers it reads. The work is tracked in #759: #762 (managers and backend detection in the agent protocol, first), #766 (permissions, audit events, helper entry), #763 (posture, findings, score), #764 (page and console), #765 (alerts from findings), #767 to #770 (the four backends), #771 (documents), #772 (`[Test]`).

## Not decided yet

- **Which findings are critical by default** (#759, question 3). The proposal is: password SSH login enabled from the Internet; no firewall with a public listener; security updates pending for more than 14 days. The maintainer's note of 2026-12-14 does not name it, so it stays a proposal and #763 does not hard-code it before it is confirmed.
- **Containers** (question 5): whether the host's manager scans app volumes. Decision 3 covers it as named paths; whether anything else is wanted is not answered.

## Open: where the posture lives

#759 puts the posture (checks, findings, score, page) in the core, and argues that a plugin runs "with the hub's privileges and no enforced permissions". Two things written since say otherwise or differently:

- [#721](../../node-ops/inventory/0721-security-collectors-for-security-posture.md) (2026-12-14) calls **Security Posture a plugin of Regulus-Plugins**: the agent reports raw facts, the plugin interprets them and computes the score.
- ECO-6 ("the core reports facts and plugins interpret them"), ECO-8 ("a feature that can be a plugin becomes one") and ECO-2 (plugins run isolated, through an API that checks permissions on every call) are in force; the reason given in #759 against a plugin (no isolation) is the state before them.

The managers that **change** a server (intrusion prevention, malware scan, integrity) are core in either reading, because a manager is core ([managers and apps](../../../managers-and-apps.md)). What needs the maintainer is only the posture half: whether the score and the findings are computed in the core, or by the Security Posture plugin from the facts the core reports, with the Protection page showing both. Until it is answered the documents say what #759 decided and mark this point, and no code for the score is written (#763 waits).

## An installation of the previous version (UPD-1)

Nothing is built, so nothing needs to be brought to an existing installation yet. The rule for the pull requests that build it: the operations are added to the executable's closed list and arrive with an update from the dashboard; the helper's socket, units and any file outside the executable belong to the unified helper's own `host-sync` work (#60, #1007 to #1013), and a pull request that adds one makes `internal/hostsync` bring it, idempotent and never overriding what an administrator set. The field the agent reports is add-only; an older agent sends nothing and is shown as "not reported", never as protected (UPD-2, UX-2). A server whose helper is not set up says so for the facts that need it.

## Not verified

No part of this is built or run on a real machine (ENG-1). The lines for each function are in [verified systems](../../../verified-systems.md) (Advanced and Complete), marked as not implemented, and the `[Test]` issue is #772.
