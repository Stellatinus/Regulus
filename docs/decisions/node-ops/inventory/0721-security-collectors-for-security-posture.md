# Security collectors in the agent, for Security Posture (#721)

- **Status:** partly done (`unattended-upgrades`, #1115; the rest is design)
- **Issues:** #721, #1115, #149, #282, #290, #451, #479, #60, #62
- **Date:** 2026-12-15 (the maintainer approved the proposal on 2026-12-14)
- **Principles:** ARCH-3, ARCH-4, ARCH-7, SEC-1, SEC-2, SEC-6, SEC-13, NODE-3, UPD-1, UPD-2, UPD-4, UX-2, ENG-4

Security Posture (a plugin of Regulus-Plugins) gives each node a score from facts the hub holds. Observing is core work ([the model of managers](../../../managers-and-apps.md)), so the facts it needs come from the agent. The plugin only interprets them (ECO-6); a node reports raw facts and the hub decides (NODE-3).

## What the maintainer decided

1. **The effective `sshd` configuration is read with `sshd -T` through the unified root helper, as a read-only operation.** Not by parsing the files, which would miss `Include`, `Match` blocks and defaults.
2. **Phase 1 has four groups**, and three facts were not selected:

| Group | Facts | Where it comes from |
|---|---|---|
| SSH | password login, root login, the protocol and key settings, as the effective values | **new**: `sshd -T` by the helper |
| Accounts | accounts with UID 0 other than `root`; members of the administrator groups (`sudo`, `wheel`, `admin`); **the number** of authorised keys per account | UID 0 and group members are **already in the inventory** ([inventory](../../../inventory.md)); the key count is **new** (a count by the helper, because other users' homes are not readable by the agent) |
| Updates | pending security updates, a restart required, `unattended-upgrades` on | the first two are **already reported** by the apt state ([#479](../../../updates.md), [#451](../packages/0451-system-packages-apt-observe-then-three-fixed-operations.md)); whether `unattended-upgrades` is enabled is **new** |
| Logins and exposure | failed logins in the last 24 hours (a count); whether a host firewall is active; the listening ports | the count is **new** (read through the helper: the journal and `auth.log` are not readable by the agent); the firewall and the ports are **already collected** ([inventory](../../../inventory.md), [network visibility](../network/0282-network-visibility-open-ports-traffic-map.md)) |

**Not in phase 1:** disk encryption, time synchronisation and the kernel version. (The kernel is already in the inventory; the other two have no collector and none is promised.)

## The design

- **One source per fact (ARCH-7).** A fact the hub already holds is **not collected a second time**: the plugin reads it from the inventory, the apt state and the ports. The new collectors add one small message to the heartbeat that carries only the new facts: the effective SSH values, the key counts, `unattended-upgrades`, and the failed-login count.
- **No secret leaves the server (SEC-6, SEC-13).** Counts and booleans and the values of named settings only: never a key, a hash, a username in a login line, a source address or a log line. The count of failed logins has no names and no sources: the maintainer chose the count, so "the top sources" of the issue is **not** collected. The inventory's rule "`/etc/shadow` is never opened" stays: accounts with an empty password need it and are therefore **not in phase 1**.
- **Root only through the helper (ARCH-3, ARCH-4).** `sshd -T`, the key count and the failed-login count are **named read operations with fixed arguments** of the unified root helper's closed list, at its lowest level. The request names an id, never a path, a user or a command; the helper reads what it needs itself, parses only the keys it names, and writes a result of counts. Whether the node's local consent applies to a read is settled by the helper's level model; until that helper exists (#60, #1007 to #1013) **these three collectors are blocked**, and nothing is built as a separate privileged unit. Everything the agent can read as its own user stays in the agent.
- **Add-only (UPD-2, UPD-4).** The message is a new field of the heartbeat with its own number, added without a new protocol version ([versioning](../../../versioning.md)). A hub ignores it from an older agent; **an older agent sends nothing, and the plugin and the dashboard show "not reported" for each fact, never ok and never zero (UX-2)**. A value an old reader does not know is shown as it is. The hub never asks an agent that did not report the field.
- **Cost on a small node (ARCH-8).** Collected at connection and then every 30 minutes like the apt state, sent only when it changed, each read bounded in time and size (ENG-6).
- **An existing installation (UPD-1).** The agent is updated from the dashboard and reports the new field after the update. The helper operations arrive with the executable; the units and the helper's socket are the part of the unified helper's own `host-sync` work. If an installation has no helper yet, the SSH, key and login facts say "not reported: helper not set up" and the rest still work.
- **The plugin may show** only what is reported: the score is computed from the facts present and says which were missing.

## Built so far (#1115)

- **The message** is `Heartbeat.security_facts` (`SecurityFacts`, field 11); each fact is `optional`, so "off" and "could not tell" differ (UPD-2, UX-2). The next facts are fields of the same message.
- **`unattended-upgrades` is read without root**: the program, apt's effective configuration from `apt-config dump` (not the files, which would miss the merge order) and the links that enable or mask `apt-daily-upgrade.timer`.
- **Served with the inventory** (`security_facts`, `inventory.system`), not with the server list: it says how well a server is defended, which not everyone who sees the servers needs (SEC-1).
- **Kept for the connection only**: the agent sends the facts again after every connection, so there is no table and no migration yet, and an offline server is "not reported" (#1112 asks for the storage; a history or the facts of an offline server would need it).
- **An existing installation** gets it with the agent's update: nothing is added outside the executable, so `host-sync` has nothing to do (UPD-1).

## Rejected

- Parsing `sshd_config` and its includes in the agent: not the effective configuration.
- `sudo` or a `sudoers.d` rule for the reads (ARCH-3).
- Collecting the same facts a second time for the plugin (ARCH-7).
- Counting by source address or by name.
- Making the agent run as root or join the `adm` group.

## Implementation issues (one per group, each with fixture files for the tool output, English and Italian texts and a line in the Complete list of [verified systems](../../../verified-systems.md))

1. Heartbeat message and the hub's storage of the security facts, with "not reported" for an older agent.
2. SSH effective configuration (`sshd -T` by the helper).
3. Accounts: the count of authorised keys (the UID 0 and group facts are read from the inventory).
4. Updates: `unattended-upgrades` enabled.
5. Logins: failed logins in 24 hours (a count).
6. `[Test]` on a real server with a real `sshd` and a log that holds failures.

The list of issues 2, 3 and 5 depends on the unified root helper. They are opened in the pull request that records this decision.
