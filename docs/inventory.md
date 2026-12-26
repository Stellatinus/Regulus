# Server inventory (#62)

The **Inventory** tab of a server's window shows what the server's agent read about the machine: network, hardware, drivers, local accounts and groups, and configuration. The hub keeps the last one of each server, so the tab shows it while the server is offline, with the time it was taken.

## Who sees it

The tab, and the two API routes behind it, need the permission **`inventory.system`**. The built-in `admin` has it; `operator` and `viewer` do not. A custom role may be given it alone: such a role sees the inventory of a server and nothing else (not even the list of servers through `/api/agents`). `inventory.read` is unchanged and still covers only the disks and their serial numbers ([Disks](disks.md)); the reason for a second permission is in [decisions](decisions/node-ops/inventory/0062-server-inventory-new-permission-fingerprint-hub-keeps-last.md), "Server inventory".

Every read and every refresh is written to the audit log (`inventory_read` with the state it served, `inventory_refresh` with its outcome), in the **Nodes** group.

## What is collected

Without privileges, as the agent's own user (`regulus`). Each part is one section; a section that cannot be read whole says what is missing and why, and the others are still sent.

| Section | What |
|---|---|
| Network | host name and FQDN, interfaces (state, addresses, MAC, MTU, speed, driver), routes, DNS servers and search domains (and the upstream servers of systemd-resolved), listening TCP and UDP ports with the process and user that owns them when the agent may see it |
| Hardware | CPU (model, sockets, cores, threads), memory and swap, block devices with their file system and mount point, PCI and USB devices, the DMI/firmware fields the agent may read, virtualization, container and cloud, boot time, operating system, kernel, architecture, time zone and locale |
| Drivers | loaded kernel modules, the driver and module version of each device, devices without a driver, NVMe firmware |
| Users and groups | local accounts (name, UID, GID, home, shell, groups, system or not, last login from `lastlog`), groups with their members, the groups that usually give administrator rights (`sudo`, `wheel`, `admin`, `docker`, `lxd`, `libvirt`, `adm`…) |
| Configuration | installed packages (dpkg, apk or rpm, at most 6,000) and pending updates, systemd services and timers with their state, cron jobs (schedule, user and the program only), the firewall in use and whether it is active, an allowlist of `sshd` settings, mounted file systems, an allowlist of `sysctl` values |

**Never collected**, and a test with a fake machine full of secrets checks it (`internal/inventory`, `TestNeverCollected`): passwords and password hashes (`/etc/shadow`, `/etc/gshadow` are never opened; the password field of `/etc/passwd` is skipped), private keys (the `sshd` host keys are not read), tokens, other processes' environment and command lines, shell history, the arguments of cron jobs and their variable assignments, credentials in mount options, and any file outside a fixed list. The agent does **not read `/etc/sudoers`**.

**Not available without a grant.** Some facts need root, and the agent is not root: the sudo rules, the firewall rules, whether an account is locked, the DMI serial numbers on most systems, other users' crontabs and the owner of a port opened by another user. The tab says so for each ("not available without a grant to the agent, which does not exist yet"); no root helper reads them yet (a follow-up).

**Size.** A snapshot is cut to at most 224 KiB (the hub accepts 256 KiB per agent message): the longest lists are halved until it fits, and the snapshot and the section say what was cut.

## When it is collected

- **At connection**, the agent sends a small header with a **fingerprint** of the cheap facts (boot id, interfaces and addresses, routes, listeners, modules, device directories, failed units, the times of a few files such as `/etc/passwd`, `/etc/group`, the package database). The hub compares it with the fingerprint it stored and asks for a full snapshot only if they differ, or if it has none (at most four such requests at a time).
- **Every 5 minutes**, the agent works out the fingerprint again and sends a full snapshot when it changed.
- **On request**, from the **Refresh now** button (`POST /api/agents/{id}/inventory/refresh`).

Collection runs beside the agent's stream and never holds up metrics or heartbeats; one runs at a time, with a limit of two minutes.

## Old agents and offline servers

An agent older than the inventory sends nothing: the tab says the agent does not report one and needs an update, and offers no refresh (the hub never sends the command to an agent that did not report the field on this connection). A server that is offline shows the last snapshot the hub kept, or says it has none. An agent in update-only mode does not collect.

## How an existing installation gets it

Through an ordinary update: the hub applies migration 0028 (`agent_inventory`) when it starts, the permission is in the code (the `admin` role has every permission; no role is rewritten), and each agent starts reporting once it runs the new version. Nothing is installed outside the executable, so there is nothing for `regulus host-sync` to do.

## API

- `GET /api/agents/{id}/inventory` answers `{agent, connected, state, can_refresh, inventory_version?, trigger?, collected_at, received_at, snapshot}`; `state` is `reported`, `not_reported` or `offline`; `snapshot` is the agent's `InventorySnapshot` in JSON (proto field names, 64-bit numbers as strings), or `null`.
- `POST /api/agents/{id}/inventory/refresh` (body `{}`) asks the agent for a new one and answers like the GET once it arrived. Errors: `404` `inventory_unavailable`, `409` `inventory_offline`, `inventory_update_only`, `inventory_not_supported`, `502` `inventory_failed`, `504` `inventory_timeout` (two minutes).

## Security facts for Security Posture (#721, partly built)

**Agreed on 2026-12-14.** The Security Posture plugin needs a few facts this page does not collect. Facts already on this page (accounts with UID 0, members of the administrator groups, the firewall, the listening ports, the pending updates) are **not collected again**; the new ones are the effective `sshd` settings (`sshd -T`, by the root helper, read only), the **number** of authorised keys per account, whether `unattended-upgrades` is on, and a **count** of failed logins in 24 hours. No key, hash, name or address leaves the server, and an agent that does not report them is shown as "not reported". Disk encryption, time synchronisation and the kernel version are not part of the first phase. See [the decision](decisions/node-ops/inventory/0721-security-collectors-for-security-posture.md).

**Built: `unattended-upgrades` (#1115).** The agent says it is on when `/usr/bin/unattended-upgrade` is there, apt's effective configuration (`apt-config dump`) has `APT::Periodic::Unattended-Upgrade` set and not `0` (and `APT::Periodic::Enable` not `0`), and `apt-daily-upgrade.timer` is enabled and not masked. No root. It is read with the state of the packages (at start, every 30 minutes and after an apt operation) and sent in `Heartbeat.security_facts` when it changed and again after every connection. The hub keeps it in memory for the connection, not in the database, and `GET /api/agents/{id}/inventory` answers it as `security_facts.unattended_upgrades` (so it needs `inventory.system`); the **Configuration** part of the tab shows it. It is **not reported** by an older agent, on a machine without apt, for an offline server and when a reading failed. Not built: the other three facts (#1113, #1114, #1116).

## Not done yet

- A root helper for the facts that need a grant (above).
- Driver updates from the dashboard, a speed test (a plugin), and the disk health, temperatures and fans of "More statistics", which belong to the disk health work (#149).
- History of snapshots and a diff between two of them (#952).
- `lastlog2` (`/var/lib/lastlog/lastlog2.db`), `wtmpdb` (`/var/lib/wtmpdb/wtmp.db`), and `pci.ids` / `usb.ids` lookups are read alongside `/var/log/lastlog` and sysfs (#953). A revoked server's `agent_inventory` row stays while archived and is deleted when the server is forgotten (`fleet.Forget`, #652).
- Nothing of this has run on a real machine as the unprivileged `regulus` user; the tests run on fake machines and on the build machine as root.
