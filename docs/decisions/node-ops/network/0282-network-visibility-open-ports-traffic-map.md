# Network visibility: open ports and the traffic map (#282, #283, proposed)

- **Status:** proposed
- **Issues:** #282, #283
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-13, SEC-2, ARCH-3, ARCH-4, UPD-2, ENG-6, SEC-4
- **Moved from:** `docs/decisions.md`, "Network visibility: open ports and the traffic map (#282, #283, proposed)" (#990)

**Proposed**, awaiting the maintainer's agreement; nothing is implemented and the kernel behaviour it relies on has not been checked on a real machine. The full page is [network-visibility.md](../../../network-visibility.md); the prototype is `design-drafts/network-v2.html`.

- **Sockets, not packets.** The agent reads the kernel's socket tables through `sock_diag` netlink (what `ss` uses), with `/proc/net/{tcp,tcp6,udp,udp6}` as a fallback, unprivileged. **Rejected:** packet capture (needs `CAP_NET_RAW`, costly, sees content), eBPF (needs `CAP_BPF`/`CAP_PERFMON` and BTF; revisit as a privileged tier), conntrack on every server (needs `CAP_NET_ADMIN`; it is the right source on a firewall node, #284), and interface counters as proof of "in use" (they stay the total).
- **Owner without root:** the socket's user, and its systemd unit or container from the socket's cgroup id. The exact process of another user's socket comes only from one fixed, opt-in root-helper operation (inode → pid, name, executable, unit; no command lines), as a privileged action of #60. **Rejected:** `CAP_SYS_PTRACE` for the agent (root in practice), `sudo ss -p` (blocked by `NoNewPrivileges`), running the agent as root (#46). The units need `AF_NETLINK` in `RestrictAddressFamilies`.
- **Labelling honestly.** Regulus's own traffic (agent connection, update download, replication) is counted exactly inside Regulus and labelled by kind; everything else is *other* with the owner Regulus could read, and what no socket explains is shown as *unattributed*. A protocol is never inferred from a port number.
- **One collector.** A single network-state collector in the agent; the inventory (#62) shows its listeners instead of collecting ports again.
- **Stored on the hub:** current listeners plus a change log (appeared, gone, owner or exposure changed, a baseline row for a new agent, flapping collapsed), not a time series. Traffic is summarised per destination per interval: 5-minute buckets for 48 hours, hourly for 30 days, capped per agent and under a global byte budget (#244). Numbers are proposals. **Rejected:** keeping raw connections.
- **Protocol:** add-only. New `AgentMessage` payloads (`NetworkState`, `TrafficReport`), `Welcome.network` saying what the hub wants, a `RefreshNetwork` command; sent only when `Welcome` asks, so no `protocol.Version` bump and the update contract is untouched.
- **Privacy:** destinations are addresses, ports, owners and bytes, never content, URLs, DNS queries or SNI. Destination collection is **off by default per node**; the hub turns it on and the node can refuse locally (deny wins). Reverse DNS by the hub is opt-in and labelled "reverse name".
- **Permissions:** `ports.read`, `traffic.read`, `destinations.read`, `traffic.configure`, all admin-only by default; viewing and switching collection are audited (coalesced per user and hour).
- **Expected ports** come only from declared sources: Regulus's own listeners, node type presets (#169), app manifests (#288), managers (#290), plus an administrator's audited acknowledgement. **Rejected:** a built-in list of "usual" ports.
- **Read-only.** Opening and closing ports belongs to the firewall manager (#290) and the firewall node (#284). The ports page makes the rule of #197 visible on every server; it does not replace the default.
- **Not decided:** whether `ports.read` should be `inventory.read`; whether destinations default on for some node types; replication of this data (#106); alerts on an unexpected port need an alerting design that does not exist.
