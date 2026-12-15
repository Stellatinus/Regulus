# Platforms

- **Status:** partly superseded
- **Superseded by:** [Containers: the agent reads its cgroup limits (#325)](../../fleet/agents/0325-containers-agent-reads-cgroup-limits.md), for the bullet "No cgroup limits"
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-8, UX-2, UPD-2, ENG-1
- **Contradicts:** ARCH-3, for the root helper of updates started by path units (being rewritten in #1013)
- **Moved from:** `docs/decisions.md`, "Platforms" (#990)

Ubuntu Server comes first because it is the system used for the first real tests. The order is:

1. Ubuntu LTS 22.04, 24.04 and 26.04, amd64 and arm64, `.deb` package (26.04 amd64 is the one run on real machines so far, #81; which systems have been run, when and on what is in [Verified systems](../../../verified-systems.md); whether 22.04 stays is decided by its check, see [Verified systems: three levels](../verification/0089-verified-systems-three-levels-major-releases-only-one.md));
2. Debian, with the same `.deb`;
3. RHEL-like distributions, `.rpm` package.

Other distributions with systemd can use the `tar.gz` archive. An apt repository or PPA for Ubuntu is postponed.

What runs where (#230; the table is in [Remote agents](../../../remote-agents.md#supported-platforms)):

- **Releases are Linux amd64 and arm64 only, on systemd.** Updates from the dashboard need systemd: the root helper is started by path units. Linux without systemd runs the agent from the `tar.gz` but gets no updates; another OS is not built.
- **An agent that cannot read something says so** instead of sending zeros (UX-2): every `MetricsReport` names its collector (`linux` or `basic`, fields 9 and 10 with `unavailable`) and the parts it could not read. Added to protocol 1 without raising `protocol.Version` (UPD-2): an older hub ignores the fields, an older agent sends none and looks as before. The hub keeps them in the stored report (an empty list costs nothing), so a metrics point says what its zeros mean. The basic collector is still chosen once at start, by reading `/proc/stat`; the Linux collector reports per report what it could not read.
- **No cgroup limits (at first; #325 and #355 added them).** CPU, load and memory come from `/proc`, so in a container they are the host's unless LXCFS virtualizes `/proc`; the cgroup now replaces memory, swap, CPU usage and the CPU count, and only the load average stays the host's. The agent reports the container it detects (`SystemInfo.container`, field 8) and the dashboard says which figures may be the host's. Reading the cgroup limits of memory and the CPU quota was left for a follow-up, which is [Containers: the agent reads its cgroup limits (#325)](../../fleet/agents/0325-containers-agent-reads-cgroup-limits.md).
- **Network filesystems and overlay are not disks.** nfs, cifs and the like belong to the server that exports them (which reports them with its own agent) and are the mounts most likely to hang; overlay is a container's view of the host's disk. A container therefore shows "No disks reported", which is not the same as "not available".
