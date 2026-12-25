# Protection: security posture and protection managers (#759)

- **Status:** decided; only the detection is built (#762), with the open points below
- **Issues:** #759, #762 to #773, #771, #721, #287, #290, #298
- **Date:** 2026-12-16 (the maintainer decided the direction on 2026-12-06 and approved the answers on 2026-12-14)
- **Principles:** SEC-1, ENG-6, NODE-6, ARCH-3, ARCH-4, ARCH-7, ECO-2, ECO-3, ECO-6, ECO-8, SEC-2, UPD-1, UPD-2, UX-2, ENG-1
- **Contradicts:** ECO-6 and ECO-8, in part (accepted exception, #1204): the posture checks, the findings, the score and the page stay in core rather than a plugin of [#721](../../node-ops/inventory/0721-security-collectors-for-security-posture.md), because core provides better performance and higher security; see "Decided: where the posture lives (#1204)".

Regulus has no single place that answers "are my servers safe, and what should I do about it?". The pieces exist apart (listening ports, #282; the firewall, #290; system updates, #298; alerts, #386). **Protection** ties them into one view. It is the name of a **page and a function**, not a component ([glossary](../../../glossary.md)): the Protection page of the dashboard and `regulus protection` of the console.

## What the maintainer decided

1. **Core managers, not an app and not a plugin** (2026-12-06; the Protection plugin extras in [#773](https://github.com/Stellatinus/Regulus/issues/773) remain in Backlog until the Host API ([#261](https://github.com/Stellatinus/Regulus/issues/261)) and plugin isolation ([#267](https://github.com/Stellatinus/Regulus/issues/267)) exist).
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

## Decided: where the posture lives (#1204)

#759 puts the posture (checks, findings, score, page) in the core, while [#721](../../node-ops/inventory/0721-security-collectors-for-security-posture.md) (2026-12-14) and ECO-6 / ECO-8 ("the core reports facts and plugins interpret them"; "a feature that can be a plugin becomes one") suggested moving the posture interpretation and score into a Security Posture plugin.

In #1204, the maintainer answered that the choice depends on which option provides **better performance and higher security**:

- **Core (#759) provides better performance:** 0 extra ~11 MB plugin process per node/hub and 0 IPC serialization overhead; posture checks and score are computed directly from the core SQLite state already held by the hub.
- **Core (#759) provides higher security:** no new plugin API surface needs to be exposed or secured to read sensitive host/security state, while the protection managers themselves stay in core per `ARCH-3` and `ARCH-4`.

**Outcome:** Security posture checks, findings, score, and the Protection page remain in **core** (`#759`, `#763`, `#764`), recorded as an explicit `ECO-6` / `ECO-8` exception justified by performance and security (`#1204`).

## How the detection is built (#762)

- **Off by default, per node** (SEC-1): `protection: true` in the node's own `agent.yaml` (`config.yaml` for the hub's own server). A switch in the dashboard is not built.
- **Root only where needed** (ARCH-3, ARCH-4): fail2ban's status and AIDE's database directory are read through `manager.detect` of the unified root helper, which answers only where the same local setting is on.
- **Never fake** (UX-2): a fact that could not be read is left out; `posture` is `absent` until its checks exist (#763).
- **Bounded, and one copy** (ENG-6, NODE-6): the hub bounds every reported string and the number of managers, keeps the latest states only in the replicated table, and drops them when the agent connects again until it reports. The live event carries no observation data until the data has its permission (#766).

## An installation of the previous version (UPD-1)

An update from the dashboard brings the detectors with the executable and the table with the migration; the root helper's units are already brought by `internal/hostsync`. The setting has a default in code (off), and no file is changed. The field the agent reports is add-only; an older agent sends nothing and is shown as "not reported", never as protected (UPD-2, UX-2). A node without the helper reports no jails and no AIDE database it cannot read. A rule for the pull requests that add operations: they are added to the executable's closed list, and one that adds a file outside the executable makes `internal/hostsync` bring it.

## Not verified

Nothing here has run on a real machine (ENG-1); only the detection of #762 is built, tested with fixtures of the tools' output. The lines for each function are in [verified systems](../../../verified-systems.md) (Advanced and Complete), marked with what is implemented, and the `[Test]` issue is #772.
