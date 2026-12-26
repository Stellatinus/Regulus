# Replication to the redundant hub: change log plus snapshot (#106)

- **Status:** decided
- **Issues:** #106
- **Date:** 2026-12-15 (approved by the maintainer 2026-12-14)
- **Principles:** NODE-6, SEC-6, SEC-12, ARCH-6, ARCH-7, ARCH-8, ENG-2, ENG-5, ENG-6, UPD-2, UPD-5, UPD-7, UX-2
- **Answers:** question 2 ("State") of #101

The maintainer approved on 2026-12-14 (comment on #106): **an application-level change log plus an encrypted initial snapshot**; plugin configuration and the server inventory are replicated; **active user sessions and the recent metrics history were excluded**; **RPO of a few seconds (at most 5 s), continuous and asynchronous**. This file records those choices with the details they need: the inventory table by real table, the mechanism, the targets, the version rules and the limits. The details are proposed for the maintainer to validate. **Nothing here exists in the code and no number is measured** (ENG-1, ENG-2); the measurement is [#1087](https://github.com/Stellatinus/Regulus/issues/1087). Guide: [hub-redundancy.md, section 4](../../../hub-redundancy.md#4-what-the-redundant-hub-replicates-106).

## What exists today (read from the code)

- The schema has 31 tables plus `schema_migrations`, the same on SQLite (default) and PostgreSQL (optional); every write goes through `internal/storage` and the packages that use it.
- `internal/storage` already reads a **consistent view** of the whole database for the backup and for the move between backends (`VACUUM INTO` on SQLite, one REPEATABLE READ transaction on PostgreSQL), and compares tables by an order-independent checksum ([0124](../../data/database/0124-moving-between-sqlite-postgresql.md)). The snapshot and the verification below reuse that code (ARCH-6).
- Three tables hold **sealed** values (AES-256-GCM under a key derived from `secret.key` and a purpose, bound to the owner by additional data): `user_totp.secret_enc`, `notify_channels.secrets`, `node_ssh.private_key_enc`. Every other secret-like column holds a **hash** (`sessions`, `pending_logins`, `api_tokens`, `enrollment_tokens`, `password_resets`, `recovery_codes`, `passkey_ceremonies`).
- There is no log of changes, no sequence number and no second database.

## 1. The inventory

One class per table, in one place in the code (ARCH-7). A table with no class is a failed test, so a new table cannot ship unclassified.

| Class | Tables | Why |
|---|---|---|
| **Replicated** | `settings`, `users`, `user_profiles`, `roles`, `role_permissions`, `user_passkeys`, `recovery_codes`, `api_tokens`, `agents`, `agent_inventory`, `enrollment_tokens`, `password_resets`, `alert_rules`, `alerts`, `audit_log`, `dashboard_layouts`, `terminal_quick_commands`, `disks`, `disk_metadata`, `disk_moves`, `disk_events`, `smart_agents`, `smart_disks` | Everything the hub needs to act as the hub: configuration, registry, people, roles, tokens, audit, inventory (#106, #62). Values that are secrets are already hashes, so they travel as they are |
| **Replicated and sealed again** | `user_totp`, `notify_channels`, `node_ssh` | They hold sealed values; see section 2 |
| **Replicated (sessions)** | `sessions`, `pending_logins`, `passkey_ceremonies` | **NODE-6** lists sessions, step-up and passkey challenges as state that is replicated, never only in one hub's memory. See "Open for the maintainer" |
| **Not replicated** | `metric_buckets`, `smart_samples` | History that a hub rebuilds from new heartbeats (the maintainer excluded recent metrics history). The redundant hub starts with a gap and **says so**: the charts show it as a gap, never as zero (UX-2) |
| **Made by the target** | `schema_migrations` | Each hub's own migrations make it (as in #124) |
| **Not in the database** | the files `pki/ca.key` and `pki/ca.crt`, `secret.key` | The root key is **not copied** (it stays on the active hub; the redundant hub gets a delegation, [0107](../trust/0107-cluster-trust-root-and-hub-channel.md)); `secret.key` is **made again** (section 2) |

Plugin configuration and the server inventory (the two items the maintainer asked about) are rows of `settings`/`agent_inventory` today; a plugin's own files stay with the plugin and are installed again from the store by the redundant hub (ECO-2), never copied as data. **The container records**: the runtime is decided (ECO-3) and a definition is replicated, never its data ([0113](0113-backlog-and-dependencies.md), row 1); the log carries typed rows, so a new table is a new class, not a new mechanism. **How a definition that lives as files under `/var/lib/regulus-apps/` reaches the redundant hub is not designed here**: [#1163](https://github.com/Stellatinus/Regulus/issues/1163).

## 2. Secrets

The maintainer's rule (#103, point 7): internal secrets are **made again** for the redundant hub and tested periodically; if one cannot be made again it is copied; externally issued credentials are copied.

- **`secret.key` is made on the redundant hub, at pairing, and never leaves it.** It is the only internal secret that the replicated data depends on.
- **A sealed column is opened on the active hub, sent inside the channel, and sealed again on arrival** under the receiving hub's key with the same additional data. The channel is TLS 1.3 with mutual authentication ([0107](../trust/0107-cluster-trust-root-and-hub-channel.md)), the receiver is the hub's own other half, and the value is never written in the clear, logged, put in an error text or in an audit detail (SEC-6, SEC-12). The values are the TOTP seeds, the secrets of the notification channels (an SMTP password, a webhook secret: *external* credentials, so they are copied, not regenerated) and the SSH keys of the nodes.
- **Hashes are copied as they are**: a session, a token or a recovery code is verifiable on the redundant hub without any key.
- **The hub's certificates** are made, not copied: its listener certificate by the redundant hub, its delegation and channel certificate by [0107](../trust/0107-cluster-trust-root-and-hub-channel.md).
- **The periodic test.** After the first sync, after every resync and **every day**, the redundant hub opens every sealed value of a sample from each of the three tables with its own key and checks the result; the answer (ok, failed, when) is part of the replication health (section 6). A failure is an alert, never silent: a redundant hub that cannot open the TOTP seeds would lock the administrators out after a failover.
- **Anything found not regenerable** during implementation is written here with its reason, copied sealed under a key of the channel, and shown in the health. None is known today.

## 3. The mechanism

**Chosen (maintainer): an application-level change log plus an encrypted initial snapshot.**

- **The log.** A table `replication_log` (sequence number, table, operation, primary key, row image, term, schema version). One helper in `internal/storage` writes an entry **in the same transaction** as every write, on both backends, so a change and its entry commit together or not at all. Entries are **idempotent**: an upsert by key, a delete by key. A sealed column is carried as the sealed value of the source and re-sealed on arrival (section 2). Keys and row images are JSON: a binary value is carried as `{"$bytes": "<base64>"}` and integers are read back with all their digits (ARCH-7).
- **The snapshot.** A consistent view of the replicated tables at sequence N (the read of #124), streamed in bounded chunks over the channel and written on the redundant hub under a temporary name; the log from N+1 follows. A chunk is encrypted by the channel; the copy at rest is protected the way the hub's own data is (secrets sealed, file and directory permissions): **the database file is not encrypted as a whole, on either hub, and this decision does not change that**.
- **Asynchronous.** The active hub never waits for the redundant hub. The redundant hub acknowledges the highest sequence it applied; the active hub removes entries every paired redundant hub has acknowledged.
- **Order and atomicity.** The redundant hub applies a batch in sequence order in one transaction. A batch it cannot apply is not skipped: replication stops with the reason and asks for a resync (ENG-5).
- **Guarding against a forgotten write path.** Every write goes through the helper, and two tests keep it so: a test that walks the schema and fails for an unclassified table, and a test that runs every write path and compares the checksums of a replica built only from the log with the source. The periodic checksum (section 6) is the net in production.

**Rejected:**

| Option | Why not |
|---|---|
| **Database-level replication** (SQLite online backup or WAL shipping; PostgreSQL streaming replication) | Two mechanisms for two backends, each with its own failure modes; SQLite has no incremental replication of its own; PostgreSQL streaming replicates the whole cluster, secrets sealed under the **source's** key included, so it cannot re-seal; it also needs the standby to be a PostgreSQL server (a new dependency on a small machine, ENG-7, ARCH-8) |
| **Snapshot plus periodic deltas** by comparing tables | The snapshot is kept (for the first sync and for a resync); using it alone as the mechanism makes the RPO the interval and costs a full scan on a small machine |
| **Database triggers** that write the log | They cannot tell a sealed column from an ordinary one and cannot re-seal; they differ between the backends; the maintainer chose the application layer. The loss is the discipline of every write path, answered by the two tests above |
| **Synchronous replication** (a write waits for the other hub) | A redundant hub that is down or slow would stop every write of the active hub: availability is lost to protect a number the maintainer set at a few seconds |

## 4. Targets

All numbers are proposals; none was measured (ENG-2). They are measured by [#1087](https://github.com/Stellatinus/Regulus/issues/1087) and revised from it.

| Target | Value | Meaning and limits |
|---|---|---|
| **RPO** | **at most 5 s** (maintainer) | In normal running the unacknowledged tail stays under 5 seconds of changes. After a sudden crash of the active hub the writes of that tail are lost. It is **not a guarantee** while replication is `paused`, `syncing` or `resync-needed`, and the health says which |
| **RTO** | detection time of [0108](../failover/0108-failure-detection-terms-and-split-brain.md) plus an activation of **at most 30 s** | Activation is: raise the term in one atomic write, start serving, announce. The 30 s is a target, not measured |
| **Planned switch** | a write freeze of **at most 5 s** | The data moves while the old hub is live (snapshot and log), then a short freeze, the last entries, the checksum, the switch ([0109](../failover/0109-announcing-and-switching-the-active-hub.md)) |

## 5. Versions

A migration **expands** the schema and an older program refuses a newer schema (UPD-5). So a redundant hub on an older schema cannot apply the rows of a newer active hub, while a newer one can apply the rows of an older one.

- Every entry carries the **schema version** it was written under. The redundant hub applies an entry only if its own schema is **the same or newer**; otherwise it **holds** the rest, the active hub keeps the log (up to its cap, section 7), and the state is `paused` with the reason. It never drops or half-applies an entry (ENG-5), and the answer says what is pending (UX-2).
- **Update order.** Hub first, then the nodes (UPD-7): the active hub is updated, then the redundant hub **before any agent**, and the Updates page shows the pause between the two. A failover during the pause is allowed and states that the data is as old as the pause.
- An older **agent** is not concerned: it does not take part in replication. A new field of the channel is add-only (UPD-2); a hub that lacks it shows replication as "not reported".
- Replication between hubs of **different release series** beyond the window of `update.CheckCompat` is not offered: the pairing is refused with the reason (the same window as hub and agent, [versioning](../../../versioning.md)).

## 6. Verification, initial sync and resync

- **Health** (a new add-only part of `regulus status`, the TUI Health section, the dashboard and the metrics): the state (`syncing`, `ok`, `paused`, `resync-needed`, `broken`), the lag in seconds and in entries, the last verified-consistent time and the last secret test. A value a hub did not report is "not known", never ok (UX-2).
- **Checksums.** Every few minutes (proposal: 10) both sides compute the per-table checksum **at the same sequence number** (the order-independent method of #124) and compare; a mismatch triggers a resync of that table or of everything, is an audit entry, and is shown.
- **Alert** when the lag stays above a threshold (proposal: 30 s for 1 minute, configurable), through the alert engine and its channels ([alerts.md](../../../alerts.md), and [0112](../out-of-band/0112-out-of-band-channel.md) for the channel that does not depend on the hubs).
- **Initial sync and resync.** A redundant hub that has no data, was away longer than the log holds, or disagrees by checksum takes a new snapshot. **Its existing copy is kept until the new one is verified**, never emptied first (ENG-5).
- **A move between SQLite and PostgreSQL** (#124) is refused while a redundant hub is paired; the redundant hub is detached first and synchronised again from the new backend afterwards (as [hub-redundancy.md](../../../hub-redundancy.md#4-what-the-redundant-hub-replicates-106) already says).

## 7. Limits

Everything the channel carries is bounded (ENG-6): the size of a batch, the entries per second and the snapshot rate (so a small hub is not starved), and the size of the log (proposal: 64 MiB or 24 hours of entries, whichever first). **When the log is full** it does not evict entries still waiting and it does not refuse the hub's writes: it stops recording, the state becomes `resync-needed` with the reason, and the redundant hub takes a snapshot when it can. A snapshot never holds the active hub's writes. The age is the oldest unacknowledged entry's, checked at every recorded write and every pull of the log (#1247). What replication costs on a Raspberry Pi Zero 2 W is **not measured**.

## Open for the maintainer

1. **Sessions.** The comment on #106 excluded active user sessions; NODE-6 (added later, 2026-12-14) lists sessions as replicated state. This file follows the principle (principles stand above decisions, GOV-3) and replicates `sessions`, `pending_logins` and `passkey_ceremonies`, so that nobody is signed out by a failover. They are hashes and short-lived, so the cost is small. If the comment is what is meant, NODE-6 needs the maintainer's change (GOV-2), not this file.
2. **Update order.** UPD-7 says hub first, then nodes. A redundant hub is a hub, so this file updates the active hub, then the redundant hub, then the agents, and accepts a pause between the two. The alternative, redundant hub first, avoids the pause but needs the rollout to start from a hub that is not the one serving.

## Implementation issues

[#1082](https://github.com/Stellatinus/Regulus/issues/1082) the classification and the log; [#1083](https://github.com/Stellatinus/Regulus/issues/1083) stream, snapshot, resync and checksums; [#1084](https://github.com/Stellatinus/Regulus/issues/1084) secrets and the self-test; [#1085](https://github.com/Stellatinus/Regulus/issues/1085) health; [#1086](https://github.com/Stellatinus/Regulus/issues/1086) versions; [#1087](https://github.com/Stellatinus/Regulus/issues/1087) the measurement. Related: [#1073](https://github.com/Stellatinus/Regulus/issues/1073) the channel, [#1079](https://github.com/Stellatinus/Regulus/issues/1079) the read-only dashboard, [#1043](https://github.com/Stellatinus/Regulus/issues/1043) two hubs on one PostgreSQL database.

## Not verified

Everything here is design, read from the code; no replication has run. The sizes, the intervals and the RPO are proposals until [#1087](https://github.com/Stellatinus/Regulus/issues/1087) is done on real machines.
