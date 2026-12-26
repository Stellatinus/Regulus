// Package smart reads the S.M.A.R.T. health of the physical disks of a machine
// (#149, docs/disk-health.md). Reading it needs root, so it has two halves,
// like the power commands (internal/power) and the system packages
// (internal/apt):
//
//   - The agent (unprivileged) leaves a request that names the one operation
//     there is, smart.read (WriteRequest); systemd starts `regulus smart-read`
//     as root when the file exists, but only on a machine where the
//     administrator turned the helper on: its path unit is installed off.
//   - The same read is disk.smart_read on the unified root helper
//     (helper_ops.go), behind the node's `smart` opt-in; the agent tries it
//     first and leaves the request file when it refuses or does not know it
//     (#1012).
//   - Helper (helper.go) is the root half. It takes no device name, path or
//     command from the request: it lists the disks itself from /sys/block,
//     keeps only names of a closed pattern (sda, nvme0n1, vda, ...), and runs
//     one fixed, read-only smartctl command for each (`smartctl --json=c --all
//     --nocheck=standby /dev/NAME`, which does not wake a sleeping disk). It
//     writes what smartctl printed, cut to a size limit, in the result.
//
// Parse (parse.go) turns the output of smartctl into the values the agent
// reports, as the drive gives them and with the attribute each comes from. It
// runs in the agent, not as root, and treats the output as untrusted: a
// drive's firmware writes part of it.
//
// It never writes to a disk, never starts a self-test, never changes a
// setting of a drive, and keeps no history: that is the hub's
// (internal/hub/smart.go). Whether disks may be read at all is the
// administrator's choice on the machine, not the hub's.
package smart
