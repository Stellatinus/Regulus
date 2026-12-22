# Server inventory: a new permission, a fingerprint, the hub keeps the last one (#62, 2026-12-10)

- **Status:** decided
- **Issues:** #62
- **Date:** 2026-12-10
- **Principles:** SEC-1, SEC-13, UPD-2, UX-2, ENG-6, ARCH-3
- **Moved from:** `docs/decisions.md`, "Server inventory: a new permission, a fingerprint, the hub keeps the last one (#62, 2026-12-10)" (#990)

- **A new permission, `inventory.system`, admin only.** `inventory.read` already existed for the disks and their serial numbers, and the operator has it. The full inventory adds the listening ports, the local accounts and the privileged groups, the packages and their versions, the services and the `sshd` settings: the attack surface of the machine. Widening `inventory.read` would have handed all that to every operator with no change on their side, so it stays as it was and the inventory has its own permission. The built-in `admin` has it (it has every permission), operator and viewer do not, and a custom role may be given it alone, which then sees the inventory and nothing else. To be reviewed by the maintainer: the alternative was to give it to the operator too.
- **Unprivileged, and honest about it.** The agent reads only what its own user may read. What needs root (sudo rules, firewall rules, account locks, most DMI serials, other users' crontabs) is reported as *not available without a grant* rather than guessed, and `/etc/sudoers`, `/etc/shadow` and the host keys are never opened. A root helper with fixed reads is a follow-up.
- **Header and fingerprint, not a timer.** At connection the agent sends only a header with a fingerprint of cheap facts; the hub asks for a full snapshot only if it differs from the stored one. The agent checks the fingerprint every 5 minutes. Hundreds of agents reconnecting after a hub restart then cost a few hundred small messages, not hundreds of full snapshots (and at most four requests run at a time).
- **The capability is the header.** The hub offers a refresh only to an agent that sent the header on this connection (UPD-2).
- **Stored as JSON of the proto message, one row per server**, with a 224 KiB cap that halves the longest lists and says so, below the hub's 256 KiB limit for an agent message. No history yet.
- **Field numbers** `AgentMessage.inventory = 10` and `Command.inventory_refresh = 20`, migration 0028, were assigned so that the SMART work (#149) can use field 11 and migration 0029 in parallel.
- **Cron jobs are shown by program only**: the arguments and the variable assignments of a crontab are where people put passwords and tokens.
- **Smaller gaps (#953):** `lastlog2` (`/var/lib/lastlog/lastlog2.db`) and `wtmpdb` (`/var/lib/wtmpdb/wtmp.db`) are read when `/var/log/lastlog` has no record; PCI and USB vendor/product names are resolved from `pci.ids`/`usb.ids` (and sysfs/udev); a revoked server's `agent_inventory` row intentionally stays while the server is archived and is deleted when the administrator forgets it (`fleet.Forget`, #652).
