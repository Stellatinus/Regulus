# Remote agents

Besides the built-in agent, a server can run `regulus agent` and be managed from the hub. The agent always connects **out** to the hub (gRPC over TLS 1.3), so the managed server needs no open port.

1. **Turn on the listener.** Remote agents are off by default. In the dashboard, **Servers** says so and someone with `servers.manage` turns them on with a port (8443 by default): the hub starts listening at once, keeps it after a restart and records it in the audit log (`GET`/`PUT /api/agents/listener`). Alternatively set `agent_listen: ":8443"` (or `--agent-listen`, `REGULUS_AGENT_LISTEN`) and restart the hub; the configuration always wins and cannot be changed from the dashboard. Open that port in the firewall only towards the servers you manage. **Turn it off again** in **Settings, Network and core** (#459, #713): while remote agents are on and were not set in the configuration file, the card **Remote agents are on** has **Turn off remote agents**, which asks first and names the servers that will be disconnected; they stay enrolled and connect again when the listener is turned on. A value of `agent_listen` in the file wins and is changed in the file (`regulus config set agent_listen ''` and a restart, or the console action).
2. **Make a token.** An admin opens **Servers → Add a server** in the dashboard, optionally names the server and gets the command to run, with a one-time token valid for one hour (`ttl` in the API changes that), the port and the **CA fingerprint** of the hub (the same thing `POST /api/enrollment-tokens` returns). The token is shown once.
3. **Enroll the agent** on the other server, once. On Ubuntu or Debian the easiest way is the installer command shown by the dashboard (see [Installation](installation.md)); by hand, with the binary already there:
   ```sh
   regulus agent --hub HUB_HOST:8443 --token TOKEN --ca-fingerprint sha256:... --data-dir /var/lib/regulus-agent
   ```
   The agent first checks that the hub's certificate is signed by a CA with that fingerprint (so the token is never sent to an impostor), creates its own key, and the hub signs its certificate. The key stays on the agent. From then on the agent only needs `--hub` and the saved credentials; the same options can go in a YAML file (`--config`: `hub`, `data_dir`, `log`, `plugins_dir`) or in `REGULUS_AGENT_*` variables. `plugins_dir` is **ignored** (#566): plugins are installed on the hubs only, an agent runs none, and one that finds the setting in an old configuration logs a warning and goes on. The key is still accepted so that an old `agent.yaml` does not stop the agent.
4. **Revoke** an agent from its server page or with `DELETE /api/agents/{id}`: its connection is closed and it can never connect again; the process stops with an error. To use that server again, delete its data directory and enroll with a new token.

How it is protected: the hub creates its own certificate authority at the first start (`pki/` in the data directory, `ca.key` readable by the owner only). Tokens are random, stored only as a hash, single use, expire after an hour and are rate limited (10 wrong attempts per 15 minutes per address). Every connection needs the client certificate of an enrolled, not revoked agent, and the agent id comes from the certificate, not from what the agent says. Client certificates last five years; there is no renewal yet. A token that was shared by mistake is listed under **Servers → Add a server → Pending enrollment tokens** (or `GET /api/enrollment-tokens`) and can be cancelled there (`DELETE /api/enrollment-tokens/{id}`); an enrollment that fails because of a bad request or a database error does not use the token up. Creating and cancelling tokens, renaming and revoking agents need `servers.manage` and go to the audit log.

**Versions.** An agent and the hub agree on a protocol version when the agent connects (the agent sends the range it speaks, the hub picks the highest both understand). On top of that the hub accepts agents of **its own release series and the previous one**: the same minor version, one minor behind (hub 0.3.x takes 0.3.x and 0.2.x), or any release of the previous major. Updating the hub first is therefore safe: its agents keep working until they are updated too. The **Servers** page marks agents that are behind the hub, or ahead of it (update the hub).

**An agent that is further behind is not lost.** A server that was switched off for months, while the hub moved two release series on, is still enrolled: the hub admits it in an **update-only session** (`Welcome.update_only`). In that session it speaks only the *update contract* (heartbeats, `Ping`, `ApplyUpdate`, `FetchUpdate`; see [Versioning](versioning.md)), which never changes meaning in any protocol version; its metrics are ignored (an agent that knows the field stops collecting them) and no other command is sent to it. The **Servers** page says "too old for this hub: connected only to be updated", and the server is a candidate on the **Updates** page like any agent that is behind: the rollout takes it **straight to the hub's version**, whatever releases it skipped. Only an agent that has no certificate, or that is *newer* than the hub, is still refused (the second with a message to update the hub); it is listed as `incompatible` with the reason. A refusal because of versions does not stop the agent service: it keeps asking, every 30 seconds at most (with a random spread, see below), so it connects by itself once the agent or the hub is updated. A revoked agent still stops for good. Development builds are never judged.

What this does not cover: an agent so old that it cannot verify the signature of today's releases (for example a build from before the repository moved, see [Updates](updates.md)). It is admitted and offered the update, but refuses the files; that server needs `install.sh` once. An agent installed before the update feature existed has no helper and needs the same.

## Supported platforms

Releases are built for **Linux on amd64 and arm64** only (`.deb`, `.rpm` and `tar.gz`; see [Design decisions](decisions/project/foundations/2026-11-28-platforms.md) for the order of the distributions). The installer refuses other architectures. What a server needs, and what it gets:

| Case | Status | What works |
|---|---|---|
| Linux amd64 or arm64 with systemd, on its own machine or a virtual machine | **supported** (Ubuntu LTS first, then Debian, then RHEL-like) | everything |
| Linux without systemd (Alpine with OpenRC, a plain container) | runs, not supported | metrics, from the `tar.gz`; no service file, and **no updates from the dashboard**: the update helper is started by systemd path units |
| Linux container: LXC/LXD, systemd-nspawn, Docker, Podman | runs, limited | see below |
| Another Unix (BSD, macOS) or Windows | not built | built by hand, the agent connects but uses the **basic collector**: time and uptime only |

**What each part of a report needs.** The agent reads files, it runs no command:

| Part | Read from | Without it |
|---|---|---|
| CPU usage | `/proc/stat` | "not available" |
| Load average | `/proc/loadavg` | "not available" |
| Memory and swap | `/proc/meminfo` | "not available" |
| Disks | `/proc/mounts`, then `statfs` on each mount | "not available"; a mount that does not answer is left out ([below](#when-a-disk-or-the-collector-does-not-answer)) |
| Network | `/proc/net/dev` | "not available" |
| Uptime | `/proc/uptime` | "not available" |
| System facts (Hello) | `/etc/os-release`, `/proc/sys/kernel/osrelease`, `/proc/meminfo`, the Go runtime (CPU count, OS, architecture) | the field is left empty |

None of these needs root or a capability; the hardened units (`PrivateDevices`, read-only system) do not hide them.

**The agent says what it cannot read.** When `/proc/stat` cannot be read at start, the agent uses the **basic collector**, which sends only the time and the uptime. Every report names its collector (`linux` or `basic`) and lists the parts it could not read (`MetricsReport.unavailable`). The hub passes both on (`collector`, `unavailable` in `GET /api/agents` and in each metrics point), the **Servers** list and the server page mark the server "limited metrics", and each widget says "not available on this server" instead of showing zeros or an empty chart. "Nothing there" is not "not available": a container with no real filesystem reports no disks, which the Disk widget shows as such. An agent older than these fields sends neither, and looks as before.

**Which disks are shown.** Only local filesystems are reported: ext2/3/4, xfs, btrfs, zfs, f2fs, jfs, reiserfs, vfat, exfat, ntfs, ntfs3 and fuseblk, one entry per device (`realFilesystems` in `internal/agent/collector.go`). Left out on purpose:

- **network filesystems** (nfs, nfs4, cifs, smb3, ...): their space belongs to the server that exports them, which reports it with its own agent; and a share whose server is gone could only show up as a mount that does not answer. An NFS server shows its exported disks; its clients do not;
- **overlay, tmpfs and other pseudo filesystems**: a Docker or Podman container, whose root is overlay, therefore shows "No disks reported". Run the agent on the host to see its disks.

**Containers.** The agent reads `/proc` as it finds it, which in a container is the host's. When it detects a container, it also reads the limits of its own control group (#325):

- **memory:** `memory.max` and `memory.current` of cgroup v2, `memory.limit_in_bytes` and `memory.usage_in_bytes` of cgroup v1. When the limit is lower than the host's memory, the Memory widget and the server's memory total show the container's limit and use (the page cache that can be given back, `inactive_file`, is not counted as used, as `docker stats` does). The limit of a group above the container's counts too: the lowest wins. Swap follows the group too (`memory.swap.max` and `memory.swap.current` of v2, what `memory.memsw.*` has beyond the memory figures in v1), never above the host's swap;
- **CPU count:** the quota (`cpu.max` of v2, `cpu.cfs_quota_us` over `cpu.cfs_period_us` of v1) rounded up, when it is lower than the CPUs the agent may run on (`runtime.NumCPU`, which follows `cpuset`). A quota of 1.5 CPUs is reported as 2;
- **CPU usage** is the container's own (#355): the CPU time of its cgroup (`usage_usec` of `cpu.stat` in v2, `cpuacct.usage` in v1) between two reports, over the quota, or over the CPUs the agent may run on without one. The first report of an agent keeps the host's figure (nothing to compare with yet);
- **load average** is still the **host's** (`/proc/loadavg`: the kernel keeps no load average per cgroup), unless the container virtualizes `/proc` (LXC and LXD with LXCFS show the container's own memory, CPU usage and uptime);
- **network** is the container's own interfaces.

Without a limit, nothing changes: the figures are the host's. The limits are read only in a container, because the cgroup of an agent on a real server is the one of its systemd service, not of the server. The agent reports the container it detects (`container` in `GET /api/agents`: the name systemd writes to `/run/systemd/container`, else `docker` for `/.dockerenv`, `podman` for `/run/.containerenv`), and the System widget shows it with a note on which figures follow the container. For the server's own figures, run the agent on the host or in a virtual machine. *Not verified on a real Docker or LXC host yet; see the `[Test]` issue for #325.*

## Limits on what an agent can send

An agent is a remote machine, and one that is compromised or buggy must not be able to exhaust the hub. The hub (`internal/hub/limits.go`) enforces:

| Limit | Value | What happens beyond it |
|---|---|---|
| Size of one message on the agent port | 256 KiB | the stream is refused (`ResourceExhausted`) |
| Streams per connection | 8 | the extra stream is refused |
| Texts (host name, versions, mount points, interface names…) | 256 bytes, no control characters | cut, cleaned |
| Disks and network interfaces per report | 64 each | the rest is cut (logged once per stream) |
| Reports | one per half of the metrics interval | the extra reports are dropped (logged once per stream) |
| Replayed reports (#334) | 1,000 per stream, 100 a second; collected within the last hour, before the minute the stream started | the rest are dropped (logged once per stream); they do not count against the limit of the live reports |
| Metrics kept for all agents together | about 256 MiB (estimated from the size of the reports) | the oldest reports of any agent are dropped first; each agent keeps at least its newest report |
| Keepalive pings from one connection | one per 15 seconds | the connection is closed (`too_many_pings`) |
| Calls without a client certificate | only `Enroll` | any other call is refused (`Unauthenticated`), including calls added later |

With one report per interval and one hour of history, a single agent keeps at most about 50 KB per report times the number of reports of that hour (for example about 36 MB at the 10 s default in the worst case, a normal host uses a few hundred bytes per report). The budget for all agents together keeps a full hour for about 500 agents with a few disks and interfaces each (a report of such a host costs about 1.3 KB in memory); with more, every agent's history gets shorter, oldest first. The dashboard port also has header and idle limits (`internal/hub/hub.go`), and one user can have at most 16 live streams (`/api/stream`) open.

## When a disk or the collector does not answer

A network or storage mount whose server is gone can block `statfs` for as long as it stays that way, and no signal ends the call. The agent therefore asks every mount at the same time, waits up to **2 seconds** in total, and sends the report **without the mounts that did not answer** (one warning in the log per mount); a mount that is still stuck is not asked again (a new call per report would only pile up stuck threads) and comes back in the reports as soon as it answers. The whole collection also runs beside the loop that sends the heartbeats: while one is still running the next is skipped, so a collector that never returns costs reports, never the connection (the hub drops an agent that stops sending heartbeats). To try it on a real machine see the `[Test]` issue for hung mounts.

## When the hub's address changes (#455, #974)

Only the agent connects, and it connects to the address in `hub:` of `/etc/regulus/agent.yaml`. A new address **of the agent's own machine** changes nothing: it connects again by itself. A new address **of the hub** does: an agent that was given an IP address keeps trying the old one. The agent trusts its hub by the fingerprint of the hub's CA, not by the address, so it only has to be pointed at the new one; it is not enrolled again.

If the configured address answers TLS with a **different CA** (wrong hub or tampering), the agent refuses to connect, logs a distinct `hub CA mismatch` error, and the agent console (`sudo regulus`) displays the `mismatch` warning state instead of generic `retrying`. The agent never acts automatically: the operator chooses whether to point it at another hub address or reset the node.

**From the agent console (primary path):** run `sudo regulus` on the agent server:

- Press **`h`** (**Change hub**): enter `HOST:PORT` and press `Enter`. The console runs `Credentials.CheckHub` (mTLS handshake against the pinned CA) before writing anything. If it succeeds, it saves `hub:` in `agent.yaml` (preserving comments, atomic write) and restarts `regulus-agent.service`. If it fails, the previous address is untouched, the console reports whether the target was unreachable or answered with a different CA, and you can retry as many times as needed (or press `Esc`).
- Press **`x`** (**Standard node reset**): after an explicit confirmation, stops `regulus-agent.service`, removes the agent's credentials and enrollment state in `data_dir`, and clears `hub:` in `agent.yaml`. The `regulus` package stays installed so the node is deactivated and ready to enroll again with a new token.

**CLI fallbacks (as root / `sudo`):**

```bash
sudo regulus agent set-hub HOST:PORT
sudo regulus agent reset --yes
```

`set-hub` checks that the address answers with the CA this agent was enrolled with (a TLS handshake only; nothing else is sent), writes `hub:` in the configuration file, keeping its comments, and restarts `regulus-agent.service`. If the address does not answer as the hub, **nothing is changed**. `--no-check` writes it anyway (for a hub that is switched off now), `--no-restart` leaves the restart to you, `--config FILE` and `--data-dir DIR` name another file or data directory. `agent reset --yes` performs the same standard node reset as `x` in the TUI (`--no-stop` skips stopping the unit).

Using a DNS name instead of an IP address lets the agent resolve it again on every reconnection, though relying on router-managed DHCP/DNS names introduces a dependency on the router itself (replacing or compromising the router can affect nodes). Mandatory mTLS CA pinning plus TUI recovery (#974) is the primary, security-first path. Remaining planned follow-ups split from #455: internal encryption of agent state and `agent.yaml` (#975), manual and automatic LAN discovery with a hub planned-update maintenance notice (#976), guided hub migration for address or primary-to-backup switches (#977, extending #109), and a future hard reset disk wipe in Backlog (#978).

## How an agent reconnects

**Looking at an agent server.** `sudo regulus` and `regulus status` on a server installed with `--role agent` show the agent: the state of `regulus-agent.service`, the hub address, the link to the hub (read from the agent's log), the agent's id and when its certificate ends. They do not show the hub's screens; see [Console and command line](console-and-cli.md).

When the connection to the hub is lost the agent waits and tries again: 1 second, then twice as long each time up to 30 seconds (`min_backoff` and `max_backoff` of the agent runtime), and every wait is a **random time between half of the delay and all of it**, so that agents that lost the hub together (a restart) do not come back together. The delay starts over at 1 second only after a connection that **held for at least 30 seconds**: a hub that accepts the agent and drops it at once does not turn the retries into a loop of one per second. If the hub closes the stream because a newer connection with the **same identity** took over, two machines hold one certificate (a cloned disk or virtual machine, a copied `/var/lib/regulus-agent`): the agent logs that and waits the longest delay each time. Give each machine its own enrollment. To see it on a real machine follow the `[Test]` issue for agent reconnection.

**A hub that goes silent** (its host lost power, a NAT forgot the connection) is noticed by the keepalive: the agent pings the hub after 30 seconds without hearing from it and drops the connection when the answer does not come within 10 seconds, so it starts reconnecting within about 40 seconds instead of the quarter of an hour TCP takes on its own. The hub does the same towards a silent agent, and refuses a client that pings more often than every 15 seconds. **Reports collected while the hub is away are kept and sent again** (#334), when the last hub the agent talked to said it takes them (a hub that stores the metrics history): the agent keeps collecting at the last interval into a ring of at most 360 reports and 512 KiB (one hour at the 10 s default), keeps the reports of the last 3 minutes it had sent as well (a hub that stopped lost them), and on the next connection sends the ring, oldest first, at most 50 a second, beside the live reports. The hub stores them in the stored history under the time they were collected, so the 1-hour, 24-hour, 7-day and 90-day charts have no gap; the 10-minute live chart and the alerts only see live reports and still show the time without them. An agent that starts while its hub is away keeps nothing until it has been connected once; an older hub, or one with the stored history off, is sent nothing. See [Design decisions](decisions/fleet/agents/0334-replaying-reports-outage.md), "Replaying the reports of an outage (#334)".

## Certificate renewal (#128)

An agent's client certificate lasts **five years**. In its **last year** the agent renews it by itself, with no token and no new enrollment: every 12 hours it looks at the end of its certificate and, when it is within 365 days, asks the hub for a new one over the connection it already has (`RenewCertificate`), **for a new key** (#653). It checks the answer (the same agent, the new key, signed by the CA it pins, and longer than the old one) and writes key and certificate **together in one file, `agent.next.pem`** (written whole and renamed into place, the directory flushed), because two files cannot be replaced at once. `agent.key` and `agent.crt` stay as they are, the old pair, until the new pair has been used for a handshake and the hub has accepted the agent on that connection; then the agent writes the new key and the new certificate into `agent.key` and `agent.crt` (each whole) and removes `agent.next.pem`. At start the agent prefers a whole `agent.next.pem` (for this agent, this CA and its own key) and ignores a damaged one. So a crash at any step leaves either the old pair or the new pair, both able to connect (the hub keeps the old certificate valid for the overlap below); a crash during the last step leaves `agent.next.pem` in place and the next start finishes it. The agent presents the new pair at its next connection; the connection that is open is not dropped. An agent updated to this release that renews for the first time gets a new key; one that renewed before keeps the key it had until its next renewal. The hub keeps the certificate that was replaced valid for **7 days**, or until the agent has connected with the new one, so a renewal whose answer was lost does not lock the agent out: it asks again with the certificate it still has. **What does not renew:** an agent that was off until its certificate ended (the hub refuses an expired certificate at the handshake: enroll it again with a new token, as before), a **revoked** agent (refused), and an agent older than this release (it never asks: its certificate is on the list that warns 90 days ahead, `GET /api/certificates`). The CA is not renewed.

## Retire a server: revoke it, then uninstall the agent (#391)

**Revoking does not uninstall.** In the dashboard, *Edit the node → Revoke* (or `DELETE /api/agents/{id}`) takes the server away from the hub: its certificate is refused and the agent is disconnected. The agent **stays installed on the machine**. What it does when it finds itself revoked (written down from the code, `internal/agent`, `cmd/regulus/agent.go`, `packaging/regulus-agent.service`): the hub answers the handshake with `PermissionDenied`, `agent.Run` returns a `RejectedError`, the agent logs *"the hub does not accept this agent: it was revoked or removed. To use this server again, remove the agent data directory and enroll with a new token"* and **exits with status 3**; the unit has `RestartPreventExitStatus=2 3`, so systemd does **not** start it again and the log is not filled. It stays stopped until someone acts.

**On the machine:** `sudo sh install.sh --uninstall` (the script is the one of the release: `curl -fsSLO https://github.com/Stellatinus/Regulus/releases/latest/download/install.sh`). It is for the **agent role** only (a server with no `/etc/regulus/role` saying `agent` is refused: a hub holds the database and is removed by hand). It tells what it will do and **asks first** (`--yes` skips the question); it stops and disables the agent, update-helper and plugin-helper units, purges the package (`apt-get purge regulus`: the settings, the helper's state `/var/lib/regulus-update` and the files an update can leave next to the executable, as the purge of #215 and #235 does), and then **asks before deleting `/var/lib/regulus-agent`** (the agent's key and certificate; `--delete-data` deletes it without asking, `--yes` alone keeps it) and removes the `regulus` user only when that directory was deleted and no hub is installed. **It does not talk to the hub or to GitHub**: it works when the hub has forgotten the server, cannot be reached, or the server is revoked. A kept data directory is said out loud, with how to enroll again: an agent that finds its credentials there does not enroll, so a reinstall with a new token needs `rm -rf /var/lib/regulus-agent` first (or `--delete-data` on the uninstall).

**On the hub, "remove" means: keep the record.** A revoked server stays in the list (`GET /api/agents?all=true`, status `revoked`) with its history: its name, when it last connected, the identity history of its disks (#148) and its audit entries (`agent_enrolled`, `agent_revoked`). Nothing is deleted after a delay: the record costs a row, the history answers "what happened to that server", and a disk that moved to another machine is explained by it. Forgetting a revoked server for good is a separate decision (see the open issue linked from #391 in `docs/decisions.md`).

**Dashboard:** the page of a revoked server and the dialog where a server is revoked say that revoking does not uninstall, and show the command to run on the machine, with a copy button, in English and Italian.

## Secured mode (design, #975)

*Design only — not implemented yet.* See [Design decisions](decisions/security/pki/0975-agent-secured-mode-internal-encryption-integrity-protection.md) for the full specification.

In **secured mode** (opt-in via `--secured` at install/enrollment or `sudo regulus agent secure enable` on an existing node), `/etc/regulus/agent.yaml` and the agent's credentials/state in `data_dir` are stored in authenticated `regulus-sealed-v1` AEAD envelopes bound to a node-local key (sealed with TPM2 via `systemd-creds` when available, with a root-managed `0600` keyfile fallback). Configuration changes go exclusively through `sudo regulus` (TUI) or privileged `regulus agent` commands. Out-of-band edits or tampering cause the agent to exit with status `4` (stopped by `RestartPreventExitStatus=2 3 4`, brought to existing installs by `regulus host-sync`) and display a `tampered` recovery state in the TUI offering only explicit operator action (change hub against the pinned CA or confirmed standard node reset). Existing plaintext installations stay in `standard` mode on upgrade until opted in.

