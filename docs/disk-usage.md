# Disk usage by service (#151)

Part of the disk history epic (#147), building on [Disks](disks.md) (#148) and [Disk health](disk-health.md) (#149).

## What the agent reads (without privileges)

Every minute (and on connect), the agent (`internal/agent/diskusage.go`) reads:

1. **Per-disk kernel I/O counters:** `/sys/block/<dev>/stat` for each physical disk (512-byte sectors read/written and I/O counts) along with `/proc/sys/kernel/random/boot_id`.
2. **Per-service I/O (cgroup v2 `io.stat`):** `/sys/fs/cgroup/system.slice/<unit>.service/io.stat`, resolving `major:minor` device numbers (including partitions and single-disk `dm`/`md` devices) to the physical disk. Multi-disk `md`/`dm` devices are kept by their own device name so writes are never misattributed to a single member disk.
   - If cgroup v2 `io` controller is absent: `cgroup_io_state = "unavailable"`.
   - If cgroup v2 `io` controller exists but `io` accounting is not enabled on `system.slice`: `cgroup_io_state = "not_enabled"`. Regulus never edits systemd units it did not create (UPD-6, ECO-5).
3. **Approximate space used by services:** once per hour, at low priority and bounded by entry count (`50,000` entries per directory) and duration (`5 s` total), the agent parses `StateDirectory`, `LogsDirectory`, `CacheDirectory`, `ConfigurationDirectory`, `WorkingDirectory`, and `ReadWritePaths` from systemd unit files and `.d/*.conf` drop-ins for active services, resolves their filesystem mount from `/proc/self/mountinfo`, and sums file sizes without crossing mount points. Unreadable directories are reported as `permission_denied` or `partial` (UX-2).

## What the hub keeps

`DiskUsageReport` travels in `AgentMessage` field 12 (`usage_version` 1, add-only in protocol 1). Older agents send nothing, which the hub reports as `not_reported`.

The hub (`internal/hub/diskusage.go`, migration `0034_disk_usage.sql`, expand-only) accumulates monotonic totals across reboots (via `boot_id` and counter-decrease detection) and service restarts, keyed by disk identity key (`internal/diskid`) so totals follow a disk that moves between servers.

- `GET /api/agents/{id}/disk-usage`: latest server state, per-disk totals, per-service I/O, and directory space.
- `GET /api/disks/io/history?key=&from=&to=&points=`: bytes written over time (SMART where available from #149, otherwise reset-safe kernel counters).
- `GET /api/disks/usage/ranking?period=24h&agent=&disk=`: service I/O ranking over `1h`, `24h`, `7d`, or `30d`, per-server cgroup state, and service directory space.

All three endpoints require `inventory.read` and write `disk_usage_read` to the audit log.

## Limits, and what is not verified

- **Not verified on a real Linux host with systemd cgroup v2 I/O accounting.** Tested with fake `/sys/block`, `/sys/fs/cgroup`, unit files, and `mountinfo` on SQLite.
- Per-process `/proc/<pid>/io` fallback requires the unified root helper (#60), which is not built yet.
