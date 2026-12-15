# Disk usage by service: read-only cgroup v2 I/O, reset-safe kernel counters, and declared service space (#151)

- **Status:** decided
- **Issues:** #151, #147
- **Date:** 2026-12-15
- **Principles:** ARCH-3, ARCH-8, ECO-5, ENG-1, ENG-6, SEC-1, SEC-12, UPD-2, UPD-5, UPD-6, UX-1, UX-2

- **Read-only cgroup v2 `io.stat`; never modify existing systemd units.** Regulus only reads `/sys/fs/cgroup/system.slice/*.service/io.stat` where cgroup v2 I/O accounting is already enabled. It never writes drop-ins or edits units it did not create (UPD-6, ECO-5). When accounting is off or unavailable, the agent reports `not_enabled` or `unavailable` and the dashboard says so (UX-2).
- **No per-feature root helper for `/proc/<pid>/io`.** Reading `/proc/<pid>/io` for other users' processes requires root, and adding a new per-feature helper would contradict ARCH-3 while the unified Go root helper (#60) is still open. Unprivileged reading uses `/sys/block/<dev>/stat` and cgroup v2 `io.stat`; per-process fallback waits for #60.
- **Reset-safe monotonic accumulation on the hub.** Kernel disk counters and `io.stat` reset on reboot or service restart. The hub compares `boot_id` and counter direction against `disk_io_totals` and `service_io_totals` (keyed by `internal/diskid`) so cumulative bytes written survive reboots and disk moves between servers.
- **SMART first, kernel counters second.** `GET /api/disks/io/history` serves SMART write counters (#149) where available and falls back to kernel I/O samples otherwise.
- **Bounded, low-priority directory space.** Service directory sizes are computed hourly from declared unit properties (`StateDirectory`, `LogsDirectory`, `CacheDirectory`, `ConfigurationDirectory`, `WorkingDirectory`, `ReadWritePaths`), bounded by entry count and time (ENG-6), without crossing mount points. Unreadable directories are reported as `permission_denied` or `partial` (UX-2).
- **Not verified on a real systemd host.** Covered by unit tests on fake sysfs/cgroup/unit trees and hub SQLite tests (ENG-1).
