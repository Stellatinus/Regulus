# Hub promotion, redundancy and failover

The guide to the result of the epic [#103](https://github.com/Stellatinus/Regulus/issues/103): promoting an agent into a hub, a redundant (standby) hub, and failover. It is **written as the design issues close**. Today **nothing here is implemented or has run**. Most sections are designed and the maintainer approved the proposal behind them (2026-12-13 and 2026-12-14); the details and every number in them are still proposals. One section is **blocked** (promotion, #105) and one **waits for the maintainer** (the out-of-band channel, #112).

Each section has a **status line**:

- *not designed*: the issue is open and has no decision; only the maintainer's inputs and the open questions are listed.
- *designed*: the decision is recorded in [decisions.md](decisions.md) and written here.
- *implemented*: code exists (linked).
- *verified*: and it was run, with the setup and result written down (see AGENTS.md: do not overstate verification).

A design issue of #103 is **not complete** until its section exists here and its decision is in [decisions.md](decisions.md). Terms are in the [glossary](glossary.md) (status "proposed in #103"); the surrounding system is in [architecture.md](architecture.md). Names are provisional.

Admin-facing instructions (commands, dashboard screens) are added **after** implementation, with the real command names. Command names that appear below, such as `regulus promote`, are *proposed*.

## 1. Overview

*Status: designed in part, none implemented. The epic is tracked in [0103](decisions/redundancy/standby/0103-promote-epic-status.md) (the state of every sub-issue, why #105 is blocked, and the questions open for the maintainer in one place); the answers to the six questions of #101 are in [0101](decisions/redundancy/standby/0101-standby-hub-umbrella.md). **Approved by the maintainer** (the proposal, not every detail): roles (#104), replication (#106), trust (#107), failure detection (#108), changing the hub (#109), the return of the old hub (#110) and the degraded agent (#111). **Blocked:** promotion (#105), which contradicts SEC-4 as written and also needs implementations that do not exist. **Waits for the maintainer:** the out-of-band channel (#112, revised after the first proposal was rejected). **Backlog:** #113, each item in its own issue. Section 12 (operations) is not written. Nothing has run on a real machine.*

Today there is **one hub per server group** and every other server is an agent ([architecture.md](architecture.md), section 1). The epic changes the rule to "one *active* hub per term" (NODE-2): other hubs may exist, but only passively (a **redundant hub**) or inactively (a **candidate**). A redundant hub receives a copy of what the active hub needs to act as the hub and takes over when the active hub is unreachable (with a majority of nodes reachable), or when the administrator forces it. **Failback is always manual.**

Baseline decisions by the maintainer (#103, and the [principles](principles.md) NODE-1, NODE-2): a single active hub at all times, so a network split must lead to temporary unavailability rather than two active hubs; terms (epochs) as the base mechanism against split brain; English and Italian in the GUI.

What does not exist in the code today: a list of hub addresses on the agent, the term concept, any replication, any role other than hub and agent. Checked on 2026-10-29 and again on 2026-12-15 for the role, the term and the hub list.

## 2. Roles and transitions ([#104](https://github.com/Stellatinus/Regulus/issues/104))

*Status: designed; the model approved by the maintainer (2026-12-13), decision in [0104](decisions/redundancy/roles/0104-node-roles-and-state-machine.md); the table of transitions is a draft the maintainer has not validated. Not implemented ([#1069](https://github.com/Stellatinus/Regulus/issues/1069), [#1070](https://github.com/Stellatinus/Regulus/issues/1070), [#1071](https://github.com/Stellatinus/Regulus/issues/1071)).*

**The model** (maintainer, 2026-12-13; NODE-1): roles `agent`, `hub` (the active one) and `hub-redundant`, never two at once; `candidate` is a transient state of an agent; `pure-hub` is a **boolean attribute of the two hub roles**. A pure hub **keeps its built-in agent** with the minimal units it needs (the hub itself, the update of Regulus and, when it exists, the Wake-on-LAN sender; most other internal features are off by default: the [list of units](decisions/redundancy/roles/1021-pure-hub-keeps-its-built-in-agent-with-minimal-units.md#the-units-of-a-pure-hub), #1021) and hosts no user workloads ([section 9](#9-agents-without-a-hub-and-workloads-on-hubs-111)); it can always be made a full hub. Roles are rows of one table of capability flags, so a new role is a new row.

**Invariants:** at most one active hub per term; a node has exactly one role; the redundant hub of a pure hub is a pure hub; a transition with a stale term is refused, and a hub that learns of a higher term stops writing. **A group always has an active hub**: the last one is never demoted.

**Where it is stored:** the hub registry decides what a node is (NODE-3); the node keeps a small state record written atomically (last role told, `pure_hub`, the highest term it has seen, the ordered hub list, a journal of the transition in progress), mirrored in the hub database. A transition is prepared, committed in one atomic write, then announced; after a crash it is undone before the commit and completed after it. How each transition is triggered, what it needs, what is saved and who is told is the table in [the decision](decisions/redundancy/roles/0104-node-roles-and-state-machine.md#the-transitions).

**What the registry holds today** ([#1248](https://github.com/Stellatinus/Regulus/issues/1248); tested in CI only): the hub database keeps the term and the ordered hub list (`cluster_state`) and the role and `pure_hub` of a node (`cluster_nodes`), replicated to a redundant hub, and tells them to agents in `Welcome` and, to agents that support it, in a later update. An active hub fills them from its state record at every start, so an existing installation, pure hubs included, needs no step (UPD-1), and again when a failover activates it; the stored term is never lowered (NODE-2). A redundant hub writes nothing before it is activated. The planned switch is not wired, so it publishes nothing yet.

```mermaid
stateDiagram-v2
    direction LR
    [*] --> agent
    agent --> candidate: promotion requested
    candidate --> agent: timeout, cancel
    candidate --> hub_active: replace the active hub
    candidate --> hub_redundant: chosen as redundant
    hub_active --> hub_redundant: replaced
    hub_active --> agent: demoted
    hub_redundant --> hub_active: failover or manual override
    hub_redundant --> agent: demoted
```

*The diagram is the list of transitions without their conditions; the table with triggers, preconditions, saved state and who is told is in the decision. The old hub returning after a failover is T9 there and is not drawn: its entry is read-only and the rest is #110. The pure-hub attribute changes by T10.*

## 3. Promoting a node ([#105](https://github.com/Stellatinus/Regulus/issues/105))

*Status: **blocked** until the maintainer confirms point 1 below. The issue was reworked on 2026-12-15 against the [principles](principles.md) (the label `heretic` was removed; the issue now carries `decision-needed`): the password step is **mandatory** (SEC-4, SEC-5), the autonomous setting is changed **only on the node** (SEC-2), "install the missing hub components" is a named operation of the unified root helper (ARCH-3, ARCH-4), and the console is English only ([the languages decision](decisions/dashboard/i18n/0482-languages-english-built-in-hub-downloads-the-rest.md)). It has **no maintainer decision** on point 1, which differs from the maintainer's earlier wording in #103. It is also an implementation issue, so ENG-3 (design before code) applies: nothing that promotes a node was written (section 13 describes the disabled skeleton). It also **cannot be built yet whatever the maintainer decides**: the flow needs the roles (#1069 to #1071), the pairing and the channel (#1072 to #1075), the replication (#1082 to #1087) and the switch (#1092 to #1096), and none of them exists. This section records what was found, so that the maintainer can decide; it does not unblock the issue.*

Maintainer decisions (#103): promotion is requested on the candidate, which generates a one-time **token**; the administrator enters it on the active hub (dashboard or TUI); the administrator's password as a second factor is wanted but may come later; a pending request expires after **at most 6 hours**; each node has a setting **accept promotion autonomously**, **off by default**. A promoted node stays inactive until the administrator chooses what it becomes: the new active hub, a redundant hub, or back to a plain agent. The active hub can also demote a node.

Proposed command: `regulus promote` with `request`, `status`, `cancel` and `demote`. The name is to be confirmed in #105.

**The check against the principles** (what the label asks for):

| Point of #105 | Principle | Result |
|---|---|---|
| The password step "wanted but may come in a second step" (maintainer, #103 point 1; open question 2 of #105: "mandatory for the first release?") | **SEC-4**: an action that gives lasting access, changes what others may do or puts root-level capability on a server needs its own permission, **step-up re-authentication**, a confirmation and an audit entry; **SEC-5**: an API token never replaces step-up | **Contradiction.** A promotion makes a node a hub that holds the group's data and can become its root of trust ([0107](decisions/redundancy/trust/0107-cluster-trust-root-and-hub-channel.md)). Step-up cannot be a later step. The principle answers open question 2 (mandatory), but it conflicts with the maintainer's own earlier wording, so **the maintainer decides** (GOV-2): either the second step is dropped, or the wording of SEC-4 is changed by the maintainer. No work-around |
| `accept promotion autonomously`, changed from the node's own console, off by default | **SEC-2**: what reaches into a node needs a grant from the hub **and** a local opt-in; **the hub can never change the node's consent**; **SEC-1**: off by default | Consistent **only if** the setting can be changed **only on the node, never remotely**. The issue asks to confirm that (proposal: yes). Under SEC-2 it is not a choice: it is required. A compromised hub can then promote only the nodes that opted in, and the documentation must say so |
| The token: random, at least 128 bits, stored hashed, single use, at most 6 hours, rate limited, constant-time comparison | SEC-6, SEC-12, SEC-4 | Consistent; the binding of the token to one candidate's key is in [0107, section 5](decisions/redundancy/trust/0107-cluster-trust-root-and-hub-channel.md#5-announcing-a-hub-change-and-the-promotion-token) |
| The setting is shown in the node's TUI and `regulus config` | ARCH-9: a setting whose wrong value could lock everyone out is changed only from the file or the console | Consistent (the console is the node's own) |
| One request at a time per group (open question 3) | none | Not a principle; **proposal: one at a time**, simplest and easiest to audit |
| The candidate sends the request over its existing connection | ARCH-5 | Consistent: the agent dials out |
| The hub knows the setting's value so the dashboard can show it | NODE-3: a node reports raw facts, the hub decides | Consistent as a reported fact, never as a grant |

**What follows once the maintainer decides:** the flow below, the states of [0104](decisions/redundancy/roles/0104-node-roles-and-state-machine.md) (T1 to T4), the pairing of 0107 and the replication of [0106](decisions/redundancy/standby/0106-replication-change-log-and-snapshot.md) are the building blocks; the orchestration, progress and rollback are this issue's. The designs it depends on (#106, #107, #109) are written and approved by the maintainer; none is implemented.

```mermaid
sequenceDiagram
    autonumber
    actor Admin
    participant C as Candidate node
    participant H as Active hub
    Admin->>C: request promotion (console)
    C-->>Admin: one-time token, valid at most 6 hours
    Admin->>H: enter the token (dashboard or TUI), with step-up
    H->>C: verify the token
    Admin->>H: choose: new active hub, redundant hub, or agent
    H->>C: execute the chosen path
    Note over C,H: steps and rollback are open in #105; step-up is shown because SEC-4 requires it
```

*Draft from the flow in #105. Not decided.*

## 4. What the redundant hub replicates ([#106](https://github.com/Stellatinus/Regulus/issues/106))

*Status: designed and approved by the maintainer (2026-12-14); decision in [0106](decisions/redundancy/standby/0106-replication-change-log-and-snapshot.md); sessions and the update order are open questions. Not implemented ([#1082](https://github.com/Stellatinus/Regulus/issues/1082) to [#1087](https://github.com/Stellatinus/Regulus/issues/1087)); **no replication has run and no number is measured** ([#1087](https://github.com/Stellatinus/Regulus/issues/1087)).*

**Chosen by the maintainer (2026-12-14):** an **application-level change log plus an encrypted initial snapshot**, continuous and asynchronous, with an **RPO of at most 5 seconds**; plugin configuration and the server inventory are replicated; recent metrics history is not. Everything the hub needs to act as the hub is replicated; internal secrets are made again for the redundant hub and tested daily; externally issued credentials are copied; **containers are replicated as definitions, never as data**.

**What the decision adds**, read from the code: one class for each of the 31 tables of the schema, in one place, with a test that fails for a table that has none; the log is written **in the same transaction** as every write, on SQLite and on PostgreSQL; the three tables that hold **sealed** values (`user_totp`, `notify_channels`, `node_ssh`) are opened on the active hub, sent only inside the channel and **sealed again under the redundant hub's own `secret.key`**, which is made on it and never copied; sessions are replicated because **NODE-6** lists them, although the maintainer's comment excluded them (a question for the maintainer, in the decision). Rejected: database-level replication (two mechanisms, and it cannot re-seal), triggers, and synchronous replication. A hub on an older schema **pauses** replication and says so; update order: the active hub, then the redundant hub, then the agents.

| Class | What |
|---|---|
| Replicated | settings, users, roles, tokens (as hashes), the registry, the audit log, alerts, inventory, disks, protection manager states |
| Replicated and sealed again | TOTP secrets, notification-channel secrets, node SSH keys |
| Replicated (state of people) | sessions, pending logins, passkey challenges (NODE-6) |
| Not replicated | the metric history and SMART samples (rebuilt from heartbeats; a gap is shown as a gap) |
| Not copied | the root key of the CA (the redundant hub gets a delegation) and `secret.key` (made again) |

**Targets, all proposals:** RPO at most 5 s; RTO is the detection time of section 6 plus an activation of at most 30 s; a planned switch freezes writes for at most 5 s. A move between SQLite and PostgreSQL (#124) is refused while a redundant hub is paired and the redundant hub is synchronised again afterwards ([decision](decisions/data/database/0124-moving-between-sqlite-postgresql.md)).

## 5. Trust and the secure channel ([#107](https://github.com/Stellatinus/Regulus/issues/107))

*Status: designed and approved by the maintainer (2026-12-14); decision in [0107](decisions/redundancy/trust/0107-cluster-trust-root-and-hub-channel.md); the validities are proposals. Not implemented ([#1072](https://github.com/Stellatinus/Regulus/issues/1072) to [#1075](https://github.com/Stellatinus/Regulus/issues/1075)); nothing here has run.*

**Chosen by the maintainer (2026-12-14):** the cluster root stays with the active hub and each redundant hub holds an **intermediate certificate** signed in advance (delegation); agents keep pinning the **root fingerprint** they pin today. The hub-to-redundant channel is **gRPC over TLS 1.3 with mutual TLS, started by the redundant hub**, as a new service on the agent listener gated by a new certificate kind; no MQTT. Delegations are renewed automatically and revoked when a redundant hub is demoted or replaced.

**What the decision adds**, read from the code and written in the decision: an agent of today verifies the hub's leaf against the pinned CA **without a pool of intermediates**, so it refuses a delegated hub. An agent that cannot check terms must not follow a hub change anyway (NODE-2), so such agents are listed as **not failover-capable** and updated first. The decision also has the promotion token (what it proves and how it is bound), the signed hub-change statement with replay protection by strictly increasing terms, a certificate lifecycle table (creation, renewal, revocation, expiry, **loss of the root key**, which is in the encrypted backup) and a threat model with the mitigation of each threat. Rejected: a shared CA key, a pre-distributed standby fingerprint, a leaf signed in advance by the root.

What exists today and the new design builds on ([architecture.md](architecture.md), section 3): a CA created by the hub, agents pinning its fingerprint, 5-year client certificates renewed in their last year (#128, #653). Every number in the decision (validities, renewal point) is a proposal; none was measured, and a Raspberry Pi Zero 2 W has not been measured either ([#1080](https://github.com/Stellatinus/Regulus/issues/1080)).

Already decided (#316, [decisions.md](decisions/security/pki/0316-certificate-kinds-every-certificate-hub-ca-says-what.md)): any new certificate issued from this CA or from one it delegates to (options A and B of #107) carries a **kind** (`regulus:<kind>:<id>`), a new kind is added to `internal/pki/kind.go`, and each service accepts only its own kind. A certificate for the hub-to-redundant channel, for example, must not pass the agent listener as an agent.

### Delegation lifecycle and root custody (#1075)

What exists is code and tests only; no redundant hub can be set up by a person yet, and none of it has run on real machines.

- **Renewal:** the channel loop of a redundant hub (`ReplicationClient.Run`, not started by any command) renews the delegation and the channel certificate when a third of the validity is left (`RotateIfDue`). A failure is logged and tried again after 1 minute, doubling up to 1 hour. `DelegationHealth` reports the status; nothing displays it.
- **Serials:** the active hub audits the serial of each delegation it signs (`replication_paired`, `delegation_renewed`), so it can be named in a revocation.
- **Revocation:** `Hub.RevokeDelegation` signs the statement with the root, unpairs the redundant hub (it gets no more data and no new delegation), keeps the statement in the node state record and audits `delegation_revoked`. A hub whose agent is revoked is refused the channel too. **No route, screen or command calls `RevokeDelegation`, and the statement is not sent to agents**: until it is, a delegation already issued stays good for agents until it expires. Demoting and replacing a hub do not exist.
- **Root custody and recovery:** the root key stays on the active hub and is in every backup. The manual procedure is [The hub machine is lost](backup.md#the-hub-machine-is-lost-1075).

## 6. Failure detection, terms and split-brain prevention ([#108](https://github.com/Stellatinus/Regulus/issues/108))

*Status: designed and approved by the maintainer (2026-12-14); decision in [0108](decisions/redundancy/failover/0108-failure-detection-terms-and-split-brain.md). **Of [#1088](https://github.com/Stellatinus/Regulus/issues/1088) the activation rule, its state, the manual override route, the metrics and the `failover.*` settings exist as code; detection is not wired**, so no hub activates by itself, and failover stays disabled on every installation until pairing writes the redundant hub's identity ([what exists and what is missing](decisions/redundancy/failover/0108-failure-detection-terms-and-split-brain.md#the-activation-rule-in-code-1088)). There is no screen for it. Fencing, the harness and the measurement ([#1089](https://github.com/Stellatinus/Regulus/issues/1089) to [#1091](https://github.com/Stellatinus/Regulus/issues/1091)) are not implemented; **no timing was measured**, on no network and on no Raspberry Pi.*

**Chosen by the maintainer (2026-12-14):** **policy B**: the redundant hub activates automatically **only when a majority of nodes report the active hub unreachable**; on a tie it stays standby and notifies the administrator; timings are configurable with conservative defaults; a hub that learns of a **higher term fences itself** (read-only) until reconciled. Partition-tolerant operation is not supported (NODE-2, [#113](https://github.com/Stellatinus/Regulus/issues/113)).

- **Term:** an integer raised by one on every change of the active hub, written **before** the new hub serves anything, never read from a clock; a node keeps the highest it has seen and refuses a lower one; the same term with another hub id is a conflict.
- **Signals:** the channel heartbeat, the agents' own view (an agent notices a dead hub within about 40 s today), and its own failed contact. **The majority is of the registered nodes, not of those that answered**: a node that is off or cannot reach the redundant hub is not a yes.
- **Proposed defaults:** 60 s of outage, 30 s to collect reports, 5 minutes of hold-down, automatic activation on; all configurable, none measured.
- **Manual override** always works, needs step-up, raises the term, ignores the hold-down but never a higher term.
- **Fencing** reuses the maintenance mode of #124: writes answer `503` `fenced`, a restart or a restore from a backup does not clear it.
- **How agents find the standby:** an ordered list of hub addresses; the second is tried only after the outage time; verified by the chain and the term. An agent that cannot check terms does not follow.
- **Test plan:** a harness with real hubs and agents and fault injection, in CI ([#1090](https://github.com/Stellatinus/Regulus/issues/1090)), asserting that two hubs never accept writes in the same term.

## 7. Changing the active hub ([#109](https://github.com/Stellatinus/Regulus/issues/109), [#977](https://github.com/Stellatinus/Regulus/issues/977))

*Status: designed and approved by the maintainer (2026-12-14); the announcement, the convergence of offline nodes, the dashboard address and the clean start are decided in [0109](decisions/redundancy/failover/0109-announcing-and-switching-the-active-hub.md); the planned switch is in #977. Not implemented ([#1092](https://github.com/Stellatinus/Regulus/issues/1092) to [#1096](https://github.com/Stellatinus/Regulus/issues/1096)). Of the planned switch with data ([#1094](https://github.com/Stellatinus/Regulus/issues/1094)) only the coordinator of the phases exists, with its API: no hub connects it to the replication, the quiesce, the term or the fence, so the API answers `503` `planned_switch_unavailable`, and there is no wizard; of the redirect from the old hub ([#1093](https://github.com/Stellatinus/Regulus/issues/1093)) only the old hub's side exists, and nothing triggers it (below); **the peer query is blocked on a decision** (how one node reaches another without a hub). No downtime was measured.*

**Chosen by the maintainer (2026-12-14), announcement:** a **signed push** over the stream the agent already has, the **ordered list of hub addresses** held by every agent, and a **signed peer query**; LAN broadcast is a hint only, always verified. **Dashboard address:** an **HTTP redirect from the old hub** when it is reachable, plus a **DNS name or floating-IP guide**; Regulus guarantees the redirect, not the address. **Clean replacement:** a new CA and a guided re-enrolment with an explicit warning. A node converges to the highest term it can verify; a node on an old protocol does not follow and is flagged. Rejected: MQTT.

**Switch with data**, on the replication of section 4: pre-sync while the old hub is live, a quiesce of at most 5 s (a proposal), final delta and checksum, then `term + 1`; the old hub keeps its data until the administrator confirms and stays fenced and available for a window (24 hours by default) for a switch back.

Two parts in #109, refined by #977 into an explicit **two-type guided migration model** (the hub never pushes a new address ad hoc):

1. **Address / IP / Hostname migration:** the same hub changes address and instructs connected agents sequentially via an add-only proto command (`MigrateHubRequest`). Every agent verifies the new address against its pinned CA (`Credentials.CheckHub`, mandatory mTLS CA pin) before atomically saving `hub:` and reconnecting; failures keep the previous address untouched.
2. **Hub node migration (primary-to-backup switch):** planned switch promoting a redundant hub to become the new primary:
   - **Mutual approval:** explicit administrator approval (step-up auth) on **both** the primary hub and the backup hub (single-use token, 15-minute expiry).
   - **Controlled quiesce & subordinate sequential handoff:** after pre-sync checks, the primary quiesces agent streams one by one (draining in-flight metrics/commands with no data loss) and transfers each agent to the backup hub. The backup remains **subordinate** to the primary throughout the transfer so authority is unambiguous until all reachable agents are moved and verified.
   - **Final delta & term bump:** final state delta and checksum verification, then `term` is raised (`term + 1`) and the new primary takes authority.
   - **Rollback:** aborting at any point before the final term bump returns already-moved agents to the primary; after the term bump, the old primary is fenced from writes.
   - **Role finalization (administrator choice):** once verified, the old primary either becomes the **backup/redundant hub** or wipes its hub state and demotes to a **standard agent**.
   - **Guided UX:** available in both the **Web GUI** (primary) and the **TUI**, in English and Italian; older agents without the add-only migration proto are flagged in pre-flight for manual `sudo regulus` (`h`) / `set-hub`.

**The dashboard address after a switch (guide for the administrator, [#1093](https://github.com/Stellatinus/Regulus/issues/1093)).** The dashboard of the new hub is at the new hub's address. Regulus **does not move that address for you**: it moves neither a DNS name nor a floating IP. What you can do:

- **A DNS name that you move (recommended).** Give users one name (for example `hub.example.org`) and let it point at the active hub. After a switch you change the record to the new hub's address (or let your own automation do it); use a short TTL (for example 60 to 300 seconds) set well before you need it, because a record cached for longer keeps sending people to the old hub. The certificate of the dashboard (see [Installation, "Reaching the dashboard"](installation.md#reaching-the-dashboard)) must cover that name on **both** hubs, or the browser warns after the move. Agents do not use this name: they follow the signed announcement and their ordered list of hub addresses, over mutual TLS.
- **A floating IP** (for example a virtual address that your network, VRRP or your provider moves between the two machines). The same rule: you configure and move it, and the certificate must cover it. A floating IP only works where both hubs are on a network that can carry it.
- **Neither:** people must learn the new address. This is what the redirect below is for.

**The redirect from the old hub (the hub's side is written; nothing triggers it yet).** A hub that accepts a signed announcement of another hub at a higher term (the signature and the certificate chain are checked against the cluster CA, and again after a restart) is fenced on its HTTP port:

- a request for a dashboard page gets a `307` redirect **only to an address that the announcement named**, and only to one written as `https://host[:port]`. Nothing of the request (`Host`, path, query, headers) goes into it, so it is not an open redirect (SEC-3). The `host:port` addresses that agents dial are not dashboard addresses: an announcement that names no `https` one redirects nothing, and the pages of the old hub still load. The announced address must be the new hub's own, not a shared DNS name that may still point at the old hub;
- a request to the API that would change something is never redirected: it answers `503` with the code `fenced`, the announced `addresses` and, when there is one, the dashboard `address`;
- reading the API, `/healthz` and `/metrics` still work. The fence does not stop the agents' connections or the hub's own jobs.

**A hub that is running today is never fenced this way**: no part of Regulus signs or sends the announcement yet ([#1092](https://github.com/Stellatinus/Regulus/issues/1092), [#1094](https://github.com/Stellatinus/Regulus/issues/1094)), and the fencing and the fenced start ([#1089](https://github.com/Stellatinus/Regulus/issues/1089), [#1097](https://github.com/Stellatinus/Regulus/issues/1097)) are not written. **A hub that is down cannot redirect**: in that case only the DNS name (or floating IP) works, and this page does not promise otherwise (UX-2).

Related follow-ups split from #455: [#977](https://github.com/Stellatinus/Regulus/issues/977) refines planned switches into two guided migration types (address/IP migration and primary-to-backup hub switch with mutual approval, sequential per-agent handoff under primary authority, and Web GUI + TUI wizard), and [#976](https://github.com/Stellatinus/Regulus/issues/976) covers LAN auto-discovery (untrusted hint verified by mTLS CA pinning) and its interaction with a redundant hub taking over while the primary is unreachable.

```mermaid
sequenceDiagram
    autonumber
    actor Admin
    participant Old as Primary hub (authoritative)
    participant New as Backup hub (subordinate)
    participant A as Agents (one by one)
    Admin->>Old: initiate guided migration & approve
    Admin->>New: mutual approval (single-use token)
    New->>Old: pre-sync & readiness checks
    loop For each connected agent
        Old->>A: quiesce stream & MigrateHubRequest (new address, term)
        A->>New: verify pinned CA (mTLS CheckHub) & reconnect
        New-->>Old: report agent verified (subordinate)
    end
    Old->>New: final delta & checksum check
    New->>New: raise term (term + 1), become active primary
    Admin->>Old: choose role: become backup hub OR demote to standard agent
```

*Proposed design from #977 extending "Part 2" of #109; full decision summary in [decisions.md](decisions/redundancy/migration/0977-guided-hub-migration-address-ip-migration-primary-backup.md). Measured downtime will be written here after implementation.*

## 8. The old hub returns ([#110](https://github.com/Stellatinus/Regulus/issues/110))

*Status: designed and approved by the maintainer (2026-12-14); decision in [0110](decisions/redundancy/failover/0110-failback-and-the-return-of-the-old-hub.md). Not implemented ([#1097](https://github.com/Stellatinus/Regulus/issues/1097) to [#1100](https://github.com/Stellatinus/Regulus/issues/1100)); nothing has run, and the harness scenarios of this section do not exist yet ([#1090](https://github.com/Stellatinus/Regulus/issues/1090)). The issue was labelled `heretic` for its first text (a gradual, node-by-node return); the maintainer's decision removed the conflict with NODE-2, and the label was removed on 2026-12-15. Two points are still a question for the maintainer, at the end of this section.*

**Chosen by the maintainer:** failback is **always on the administrator's confirmation**, and keeping the new hub is a normal result; the method is the **atomic switch once caught up**, as in section 7 with the roles swapped; what the old hub did that never reached the new one is **excluded and saved to an inspectable export**; the administrator is **notified when the hubs are in sync**.

1. **The old hub starts fenced** and learns the current term from the new hub, from any node, or from the out-of-band channel; after a crash or a restore from a backup the rule is the same, and a hub that cannot learn the term stays fenced.
2. **Realignment:** it becomes a redundant hub of the new one by a snapshot, its own database kept aside; the root key, still on it after a failover, is **handed to the new active hub**. This file asks for the administrator's acceptance first (a question for the maintainer).
3. **The unreplicated tail** goes to a read-only export in the dashboard: never applied, never showing a secret value.
4. **Failback** is offered after the returned hub has been in sync and healthy for 30 minutes (a proposal), needs step-up and a confirmation, and is never automatic. Rejected: node by node, and automatic after a hold-down.

```mermaid
sequenceDiagram
    autonumber
    actor Admin
    participant H1 as Old hub (returns)
    participant H2 as Active hub (term N+1)
    H1->>H1: starts fenced (read-only)
    H1->>H2: ask the current term
    H2-->>H1: term N+1, hub id
    Admin->>H2: accept the realignment (step-up)
    H2->>H1: snapshot, then the change log
    H1->>H1: save the unreplicated tail to an export
    H2-->>Admin: notify: in sync, healthy
    Admin->>H2: fail back, or keep this hub
    H2->>H1: atomic switch: term N+2, roles swapped
```

*A hub that never returns is removed by the administrator, with step-up, and another node is promoted. If it held the root key, nothing Regulus holds can revoke it: a question for the maintainer in the decision.*

**Rejected:** a gradual, node-by-node return (two hubs managing different nodes: NODE-2; it belongs to the partition-tolerant operation of the backlog), an automatic failback after a hold-down (NODE-2), discarding the unreplicated tail with no trace, and applying or merging it automatically.

**Scenarios for the failover harness** ([#1090](https://github.com/Stellatinus/Regulus/issues/1090)): the old hub returns after a clean outage, after a crash, after a restore from a backup and after being isolated while alive, with no way to learn the term, and a failback that fails at each phase; each asserts that the old hub never accepts a write after it learned of a higher term ([0110, section 7](decisions/redundancy/failover/0110-failback-and-the-return-of-the-old-hub.md#7-scenarios-for-the-harness)).

**Open for the maintainer** (both in the decision): whether the old hub may realign by itself, as the issue's hypothesis says, or only after the administrator accepts it, as proposed here because a returning hub is not trusted by itself (SEC-4); and which way the root key goes when the removed hub held it (restore from the backup, a new CA, or moving the key at the failover).

## 9. Agents without a hub, and workloads on hubs ([#111](https://github.com/Stellatinus/Regulus/issues/111))

*Status: designed and approved by the maintainer (2026-12-14); decision in [0111](decisions/redundancy/degraded/0111-agent-without-hub-and-workloads-on-hubs.md). Not implemented ([#1076](https://github.com/Stellatinus/Regulus/issues/1076) to [#1078](https://github.com/Stellatinus/Regulus/issues/1078)); the supported minimum of a pure hub is **not measured** ([#1080](https://github.com/Stellatinus/Regulus/issues/1080)).*

**What an agent keeps and loses.** It keeps running everything on its node (containers and services), the local console and `regulus status`. It loses what needs a hub: the dashboard and the API, new enrollments and certificate renewals, updates (an agent **never** updates itself, UPD-7 and UPD-8), commands such as privileged actions, the terminal and power, plugins (they run on hubs only), alerts. Metrics are kept in a bounded ring (360 reports, 512 KiB, as in #334) and sent again when a hub is back. The decision has the whole inventory with the source of each row.

**Reconnection.** An ordered list of hub addresses; a hub with a **lower term** than the agent knows is refused, one with a **higher term** is followed only after its signed statement is verified, the same term with another hub id is refused as a conflict. `regulus status` and the TUI show "no hub since …", the last term and the list, in both languages.

**Pure hub and workloads.** A pure hub hosts no user workloads; a module such as nginx or Tailscale is allowed by an optional `pure_hub_allowed` key of the plugin manifest that an administrator approves, with a memory limit (the runtime has none today). Switching to pure is refused while workloads exist, and names them (#986 moves them); switching to full is always allowed. A hub that is **not** pure warns that its workloads are not redundant and marks them "hosted on hub".

**Not yet:** the minimum hardware of a pure hub, because nothing was measured on a Raspberry Pi; whether local actions taken without a hub reach the audit log afterwards.

## 10. Out-of-band channel ([#112](https://github.com/Stellatinus/Regulus/issues/112))

*Status: direction given by the maintainer (2026-12-14, the first proposal was rejected); revised design in [0112](decisions/redundancy/out-of-band/0112-out-of-band-channel.md), **waiting for the maintainer on four questions** (below). Implementation issues are opened ([#1149](https://github.com/Stellatinus/Regulus/issues/1149), [#1150](https://github.com/Stellatinus/Regulus/issues/1150), [#1151](https://github.com/Stellatinus/Regulus/issues/1151), [#1152](https://github.com/Stellatinus/Regulus/issues/1152), [#1153](https://github.com/Stellatinus/Regulus/issues/1153), [#1154](https://github.com/Stellatinus/Regulus/issues/1154), [#1155](https://github.com/Stellatinus/Regulus/issues/1155)); three of them carry `decision-needed`. **The channel is not available:** only a disabled skeleton of the command authentication exists (#1151): no transport, nothing can be linked or commanded, and nothing has run.*

**Chosen by the maintainer:** the first providers are **SMTP email and a Telegram bot** (a generic webhook and a self-hostable provider are deferred); an incoming command is secured by **a sender allowlist plus the administrator's TOTP**; storms are limited by **deduplication per event and term, exponential backoff and a periodic digest**.

**What the design adds** (a proposal inside that direction):

- **Provider interface:** `Send`, `Receive`, `Health` in `internal/notify`, which already sends email, webhooks and ntfy and receives nothing. Email is **outbound only** at first (a sender address is not proof). Telegram sends and receives; the hub dials out, only one hub polls the bot at a time, and the bot token is sealed and replicated like the other channel secrets.
- **Command authentication:** a numeric Telegram id linked to a Regulus user, the user's current TOTP (used once, no recovery code), the hub id and the **term** in the command, a second confirmation for changes of the active hub, a new permission checked now and intersected with the owner's rights, and an audit entry that never holds the code or the chat text. A **threat analysis** (twelve threats with what stops each and what is left) is in [0112, section 4](decisions/redundancy/out-of-band/0112-out-of-band-channel.md#4-threat-analysis-of-the-command-path).
- **Rate limiting and escalation:** one message per event and term, backoff (5 minutes, 15, 1 hour, 6 hours: proposals), at most one digest an hour while unstable, and an unacknowledged event goes to every channel after 30 minutes; every number is a proposal and none was measured.
- Messages carry no secret and no node names by default (SEC-13), in English and Italian.

**Questions for the maintainer** (kept open; nothing is worked around, GOV-2):

1. **The external uptime service** (Pulsetic, UptimeRobot) **as the default**, as the maintainer's note suggests: it would switch on by default something that tells a third party about the group, against SEC-1 and SEC-13, and needs either an internet-reachable hub or a secret heartbeat address. The design offers it as a **documented, opt-in option**, the only reliable way to notice that **both hubs** are down; it can notify but cannot carry an override. The vendors' documentation was not read.
2. Is the allowlisted identity plus TOTP plus a second confirmation accepted as the **step-up of SEC-4** for a command over a chat, where a password cannot be typed?
3. The Telegram Bot API puts **the bot token in the address** of every request; SEC-6 says a secret is never in an address. Is that acceptable for a provider whose API requires it (sealed, never logged, stripped from errors)?
4. Email **outbound only** at first: right, or must a mailbox command too?

## 11. Not yet ([#113](https://github.com/Stellatinus/Regulus/issues/113))

*Status: recorded item by item in [0113](decisions/redundancy/standby/0113-backlog-and-dependencies.md); **every item has its own issue** and none is dropped. The issue stays open: only the maintainer can drop an item, and the issue is labelled `decision-needed`. Nothing here is implemented.*

Parked on purpose, each in its own issue: redundancy of a single container ([#1157](https://github.com/Stellatinus/Regulus/issues/1157)), more than one redundant hub with priority ([#1158](https://github.com/Stellatinus/Regulus/issues/1158)), microcontroller (ESP) hubs ([#1159](https://github.com/Stellatinus/Regulus/issues/1159)), partition-tolerant operation ([#1160](https://github.com/Stellatinus/Regulus/issues/1160); policy A of #108 and the gradual failback of #110 belong to it, and it would need a change to NODE-2, which is the maintainer's), direct links between nodes ([#1161](https://github.com/Stellatinus/Regulus/issues/1161)), the final nomenclature ([#1162](https://github.com/Stellatinus/Regulus/issues/1162)); other node types are in [#160](https://github.com/Stellatinus/Regulus/issues/160) and the zero-data-loss migration of workloads in [#986](https://github.com/Stellatinus/Regulus/issues/986).

**The container runtime is decided** (Docker with Compose, ECO-3, 2026-12-15): a container is replicated as a definition, the image only as a reference pinned by digest, never its volumes. **A gap was found:** the definition of an app lives as root-owned files under `/var/lib/regulus-apps/`, which the replication design does not list, so how it reaches the redundant hub is a design issue ([#1163](https://github.com/Stellatinus/Regulus/issues/1163)). The peer query of section 7 is blocked on the node-to-node transport of #1161. Places that assume **one** redundant hub (the activation rule, the one hub that polls the out-of-band bot, the re-alignment of a returned hub) are listed in #1158.

## 12. Operations

*Status: not written.* How to check replication health, how to test a failover safely and troubleshooting are written **after** implementation, with the real commands. This guide is not done until that section has been run by someone other than its author on a test group (a hub, a redundant hub and two agents).

## 13. Promotion and demotion flow ([#105](https://github.com/Stellatinus/Regulus/issues/105))

*Status: **not available**. Only a disabled skeleton exists (the request manager, the RPCs, the routes, the `hub.promote` permission and part of the `regulus promote` command); the hub refuses every promotion and demotion and changes nothing. What is missing and what is only proposed: [0105](decisions/redundancy/roles/0105-regulus-promote-flow.md). The blocker of section 3 still stands.*
