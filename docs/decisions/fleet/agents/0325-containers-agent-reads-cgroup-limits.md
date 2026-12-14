# Containers: the agent reads its cgroup limits (#325)

- **Status:** decided
- **Issues:** #325
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #996
- **Moved from:** `docs/decisions.md`, "Containers: the agent reads its cgroup limits (#325)" (#990)

In a container the agent reported the host's memory and CPU count. It now reads the limits of its own cgroup, but only when it detects a container (`internal/agent/cgroup.go`):

- **Only in a container.** On a real server the agent's cgroup is its systemd service, and a `MemoryMax` on the service is not the server's memory. The detection is the one that already fills `container` (`/run/systemd/container`, `/.dockerenv`, `/run/.containerenv`), which a container the agent cannot recognise escapes: it keeps the host's figures, as before.
- **Both versions of cgroup.** v2 (`memory.max`, `memory.current`, `memory.stat`, `cpu.max`) and v1 (`memory.limit_in_bytes`, `memory.usage_in_bytes`, `cpu.cfs_quota_us`). v1's "unlimited" is a huge number, not a missing file, and is read as no limit. A container with its own cgroup namespace sees its group as the root of the mount; otherwise the group is found from `/proc/self/cgroup`, and the groups above it are read too, the lowest limit winning.
- **Memory used is `current` minus `inactive_file`**, as `docker stats` does, so the page cache that can be given back does not look like pressure. Total and available follow from the limit. A limit above the host's memory is not a limit.
- **CPU usage and swap follow the cgroup too (#355).** CPU usage is the CPU time of the group between two reports (`usage_usec` of `cpu.stat` in v2, `cpuacct.usage` in nanoseconds in v1) over the elapsed time, divided by the quota, or by the CPUs the agent may run on when there is no quota (`runtime.NumCPU`, which follows `cpuset`). The first report, and any over less than one second, keep the host's figure from `/proc/stat` and do not move the previous reading. Swap is `memory.swap.max` and `memory.swap.current` (v2; `max` is no limit, 0 is no swap), or in v1 what `memory.memsw.*` has beyond the memory figures (nothing is read when the kernel has no swap accounting). A swap limit above the host's swap is not more swap; a group without a limit keeps the host's total and shows its own use. **The load average stays the host's:** the kernel has no per-cgroup load average, and the System widget says so.
- **Not done:** the load average (no source). The reading was checked against fixtures for v2 and v1 and on this build's own cgroup v1 container; a Docker with a `--memory` limit on a real host has not been tried, which is the `[Test]` issue for #325.
