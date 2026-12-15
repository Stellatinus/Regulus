# Plugin isolation without containers: one user, systemd sandbox, install record (#267)

- **Status:** proposed (the three choices below are approved by the maintainer, 2026-12-14; everything else is the proposal of this page and waits for the pull request to be accepted)
- **Issues:** #267, #1055
- **Date:** 2026-12-15
- **Principles:** ECO-2, ECO-4, ECO-5, ARCH-3, ARCH-4, ARCH-8, SEC-1, SEC-4, SEC-6, SEC-7, SEC-12, NODE-6, UPD-1, UPD-6, ENG-1, ENG-2, ENG-3, ENG-6
- **Answers:** the design asked by #1055 ("each plugin in its own sandboxed process"); it is the enforcement layer under the Host API of #261 and the permission checks of #1019

The maintainer approved on 2026-12-14 (comment on #267):

1. **Dedicated directories with strict systemd sandboxing**, not micro-volumes (a per-plugin image or overlay).
2. **The system-interaction log is only what the Host API mediates, plus the install record**; no audit framework, no eBPF.
3. **Linux only**, as plugins are on hubs only (ECO-2, #566).

Nothing here is built. No code comes before the implementation issues are agreed (ENG-3). Nothing was run on a real machine (ENG-1): every statement about what a systemd option does is the documented behaviour of systemd, not something measured here; the `[Test]` issue of the last section is for that.

## What a plugin is protected from, and what is out of scope

Today a plugin on the hub runs as the hub's own user and can read the database, `secret.key`, the CA key and `/etc/regulus/regulus.env` ([runtime](../../../plugins/runtime.md), "Security"). The goal is that a plugin that is **buggy or hostile** can reach only: its own program, its own data folder, the folders an administrator approved for it, the network the administrator approved, and the Host API (which checks every call, #1019). The threats, and what answers each:

| Threat | Answer |
|---|---|
| Reads the hub's secrets or database | another user, and the hub's folders unreadable and, for the paths that exist, listed as inaccessible in the unit |
| Writes outside its folders | `ProtectSystem=strict`, nothing writable but its state folder and the approved folders |
| Gains privileges | `NoNewPrivileges`, an empty capability set, no setuid |
| Reaches the network or other users' sockets | address families limited by the approved permission; its own socket is the only one it is given |
| Exhausts the machine | memory, CPU, process and I/O limits from the manifest, with defaults |
| Leaves things behind after removal | the install record (below) |
| Claims more than it was approved | the host checks the approved permissions on every call; the unit is built from the **approved** set, never from what the manifest asks |

**Not protected, and the page says so:** a kernel bug (the kernel is shared), and anything the administrator approved: a plugin given `network` can talk to the whole network (the filter is by address family and, with the cgroup address filters of systemd, by address range, never by host name); a plugin given a writable folder can fill it. This is **not** a way to run arbitrary third-party code safely: that stays later (#23).

## 1. Identity: one user and one group per plugin

- On install the root helper creates a **system user and group** for the plugin, named `regulus-p-` and the first 8 hex digits of the SHA-256 of the plugin id (always 16 characters: a plugin id can be 40 and a user name is limited to 31). The install record maps the id to the name. No login shell, no home, no password, no supplementary group. The numeric ids come from the system range, allocated by `systemd-sysusers` (a `sysusers.d` file written by the helper); Regulus does not choose them.
- **Removed on uninstall**, and only if the install record says Regulus created it (ECO-5, UPD-6): a user the administrator made with the same name is never touched, and the install is refused with a clear message.
- **Several nodes.** Plugins run on hubs only, and the redundant hub has the same plugins (ECO-2). Each hub has its own users with their own numbers; a plugin's data moves between hubs by name, never by owner, so a restore gives the files the owner of the machine they land on.
- **Rejected: systemd `DynamicUser=`.** It would remove the user creation and removal, but the numeric id is not promised to be the same across restarts for files outside the state folder, and a folder an administrator approved for a plugin would then need re-owning each time.

## 2. Confinement: a systemd template unit

The helper installs one **template unit**, `regulus-plugin@.service`, once (written by the package and by `regulus host-sync` for an installation that lacks it, UPD-1), and a **per-plugin drop-in** generated from the approved permissions. The hub never writes a unit and never starts a program as another user: it asks the helper for named operations (`plugin-start`, `plugin-stop`, `plugin-restart`, each naming an installed plugin id, nothing else), which the helper re-checks against its own install record (ARCH-3, ARCH-4). Polkit rules and `sudoers` entries are **rejected** for this (ARCH-3: no sudo rule, no per-feature privileged path).

What the template sets, and what each gives and does not give:

| Setting | Gives | Does not give |
|---|---|---|
| `User=` the plugin's user, `Group=` its group | file permissions keep it out of the hub's files | nothing against a kernel bug |
| `NoNewPrivileges=yes`, `CapabilityBoundingSet=` (empty), `AmbientCapabilities=` (empty), `RestrictSUIDSGID=yes` | no way up by setuid or capabilities | |
| `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `PrivateDevices=yes` | the file system is read-only except what is named; its own `/tmp`; no devices | a plugin can still *read* world-readable system files |
| `StateDirectory=regulus-plugins/%i`, `UMask=0077` | its one writable folder, `/var/lib/regulus-plugins/<id>`, outside the hub's `/var/lib/regulus` | |
| `InaccessiblePaths=/var/lib/regulus /etc/regulus` | a second line behind the file permissions for the hub's secrets | |
| `ReadWritePaths=` / `ReadOnlyPaths=` from the **approved** folder grants only | exactly the folders approved, and no others | the helper refuses a grant that is, or is below, a forbidden path (the hub's folders, `/proc`, `/sys`, `/dev`, `/boot`, the runtime socket of the container engine); a link inside an approved folder can lead out only to where the plugin's user may go anyway |
| `ProtectKernelTunables`, `ProtectKernelModules`, `ProtectKernelLogs`, `ProtectControlGroups`, `ProtectClock`, `ProtectHostname`, `ProtectProc=invisible`, `ProcSubset=pid` | no kernel settings, no other users' processes | |
| `RestrictAddressFamilies=AF_UNIX` and, only with an approved network permission, `AF_INET AF_INET6` | no network unless approved | no filter by host name; address ranges only through `IPAddressAllow=` |
| `RestrictNamespaces=yes`, `RestrictRealtime=yes`, `LockPersonality=yes`, `SystemCallArchitectures=native`, `SystemCallFilter=@system-service` minus `@privileged @resources` | a smaller kernel surface | a seccomp filter is a list, not a proof; it is a layer, not the wall |
| `MemoryMax=`, `CPUQuota=`, `TasksMax=`, `IOWeight=` from the manifest's limits, with defaults | one plugin cannot take the machine (#111 asks the same for a pure hub) | the defaults are **not measured** (ENG-2); the `[Test]` issue measures them on the Pi Zero 2 W |
| `Restart=on-failure` with the rules of today's supervisor | the same restart and give-up behaviour | |

`MemoryDenyWriteExecute` is left **off** by default, because a plugin written in a language with a just-in-time compiler needs it off; the manifest cannot turn a protection on or off, only ask for a permission the administrator then approves.

**Landlock** and `bubblewrap`-style wrappers are not used: they need the plugin to apply them to itself or a wrapper program in the middle, and the unit gives the same file-system confinement without either. They can be added later as another layer.

**How the hub reaches the plugin.** Today the hub starts the plugin and connects to a socket in a directory of its own (mode 0700). With another user the socket must be reachable by the hub user and by no other. Two ways, to be decided by a prototype in the implementation issue, each with the same rule: **the plugin's process must not get the hub's group**, because the hub's folders are readable by it: (a) systemd **socket activation** (`SocketUser=` the plugin, `SocketGroup=` the hub's group, mode 0660): the SDK reads the passed descriptor, and the old way (a socket path in the environment) stays for plugins that do not; (b) a folder per plugin made by `RuntimeDirectory=`, with an access list that lets only the hub user connect.

**Without systemd** (a hub started by hand): the plugin does not start, and the page for the plugin says why. The old way (the hub's own process) is kept only with `plugins.isolation: none` set **in the configuration file** by the administrator, with a loud warning in the dashboard and the log: it is never the default and never one click (SEC-7, ARCH-9).

## 3. Folders and permissions

A plugin that needs a folder (to read the system's mail spool, to write to a backup share) declares it in the manifest as a **named request** with a path, read-only or read-write, and a reason; an administrator approves it **after seeing it** (ECO-4: nothing grants itself anything; SEC-4: it is a change to what code on the server may reach, so it needs its own permission, step-up and an audit entry). The path is read from the **signed package** by the root helper, never from the request the hub leaves (ARCH-4: a request names ids, not paths); the request says "approve folder grant N of plugin X at version V". The approval is stored by the helper in a root-owned file, and the unit's drop-in is built from it. A new version that asks for more than was approved **does not start** until the administrator approves the difference, and it never gets more by an update alone (UPD-6, ECO-4).

## 4. Micro-volumes (rejected, for now)

A per-plugin file-system image or overlay would give a plugin its own root, so it would not even see the host's files. It costs a loop device or an overlay mount per plugin, memory on the smallest machine (ARCH-8: the floor is a Pi Zero 2 W), and a way to build and update the image; and for the threats above it adds little over `ProtectSystem=strict` with the named folders. The maintainer chose directories. It can come back if a plugin needs a different root file system, as a new decision.

## 5. The system-interaction log: what the host mediates, and the install record

**Only what passes through the Host API is logged** (maintainer's choice). Anything a plugin does inside its own state folder is not, because it is removed with the folder. The log has two parts, bounded (ENG-6) and with no values (SEC-12):

- **Counters per plugin and per operation**: calls, denied calls, the time of the last one. The operations are a closed list (the Host API, #261), so the number of counters is bounded by the list, not by what a plugin does.
- **Effect records**: each call that **changes something outside the plugin's own state folder** (a notification channel made, a setting written, a folder grant used to create something, a request to a manager) is stored one by one with the plugin, the operation, the id of the thing it made, and the time, and **never with a value or content**. They are in the hub's database, so they are replicated to the redundant hub (NODE-6). A plugin has a cap on stored effects; **over the cap the new effect is refused** with an answer that says so, and the incumbent is not evicted (ENG-6). An operation that has an inverse says so, and "remove what this plugin did" runs the inverses; the others are shown as a list for the administrator to handle.
- A **denied** call is counted, and written to the audit log **once per plugin and operation per hour** with the count, so a plugin that loops cannot push out what an administrator needs (SEC-12).

The dashboard shows both on the plugin's page: what it called, what it was refused, what it created.

## 6. Clean removal: the install record

The helper keeps one **install record** per plugin, in a root-owned folder, written **before** it changes anything and updated step by step (ENG-5: a refused or interrupted install leaves a record that lists what was done so far, and removal can finish it): the plugin id and the versions installed; the user and group it created (name, numeric id); the folders it created (program, state, approved grants); the unit drop-in and the `sysusers.d` file; the effect records are in the database and referred to by plugin id. Nothing else is created by an install, because the Host API and the unit are the only ways in; **no firewall rule** is created by the plugin layer (a plugin that needs one asks the firewall manager, ECO-6).

**Removal** (needs its own permission and step-up, SEC-4) stops the unit, runs the inverse of the effects the administrator chose, removes the drop-in, the user and the group, the program folders and the record, **and keeps the state folder** unless the administrator also chose *delete its data* with a typed confirmation (ECO-5: removing software never deletes its data by default, SEC-4: destroying data needs proof and confirmation). An interrupted removal is finished from the record, not repeated blindly. The record format is Regulus' own; the same idea in the installer repository (Stellatinus-Installer#6, not read for this page) may share it later, and nothing here waits for it.

## 7. Updates and rollback of one plugin (#20)

The layout is the side-by-side one already designed (`<plugins dir>/<id>/<version>/` and `current`, [store](../../../plugins/store.md)); the unit runs the program through `current`, so an update is: the helper verifies and stages as today, switches `current`, and restarts the unit; a rollback is the switch back. The state folder is **shared by all versions** and is not snapshotted. Whether a plugin may be rolled back across a change of the format of its own data is **not decided here**: it needs the manifest to say it, which is a manifest change (an open point of the implementation issue, not invented in this page).

## 8. Installations that exist, and the first plugins

- **An installation that has plugins already** has them running as the hub's user with no record. `regulus host-sync` (UPD-1) installs the template unit and, for each plugin found in the plugins folder with no record, **adopts** it: it creates the user and the record and moves it to the new way, never changing what an administrator set (UPD-6). Until it has run, the old way works as it does today. Tested from an installation without it.
- **Mira and Haedus** are named in #267 as real test cases; their repositories are outside what this page could read, so nothing here depends on them. Each states in its manifest what it needs (a folder, the network); that is the first real use of section 3. The **development node** (#168) no longer exists (NODE-5), so it is not a case.

## Implementation issues (milestone M6)

1. [#1125](https://github.com/Stellatinus/Regulus/issues/1125): the template unit, the per-plugin drop-in builder and the root helper's named operations (`plugin-start`, `plugin-stop`, `plugin-restart`); the supervisor asks instead of starting (#1055).
2. [#1126](https://github.com/Stellatinus/Regulus/issues/1126): the user and group, the `sysusers.d` file and the **install record**, with removal from the record (also an interrupted install).
3. [#1127](https://github.com/Stellatinus/Regulus/issues/1127): the manifest's `limits` and folder grants, the approval flow with step-up and audit (with #1019, the Host API checks).
4. [#1128](https://github.com/Stellatinus/Regulus/issues/1128): counters and effect records; the plugin's page shows them; the inverse operations.
5. [#1129](https://github.com/Stellatinus/Regulus/issues/1129): `regulus host-sync` adopts existing plugins; the `plugins.isolation: none` escape.
6. [#1130](https://github.com/Stellatinus/Regulus/issues/1130): the way the hub reaches the plugin's socket (the prototype that chooses between socket activation and a per-plugin folder).
7. [#1131](https://github.com/Stellatinus/Regulus/issues/1131): `[Test]` on a real VM: a hostile test plugin (reads `secret.key`, writes outside, opens a socket, forks without end, asks for a folder it was not given) is refused each time, and removal leaves nothing; the default limits on a Raspberry Pi Zero 2 W.
