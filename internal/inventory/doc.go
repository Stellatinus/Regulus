// Package inventory reads, without privileges, how a Linux machine is built
// and set up (#62, docs/inventory.md): its network (interfaces, addresses,
// routes, DNS, listening ports), its hardware (CPU, memory, block devices,
// PCI and USB devices, the firmware tables, virtualization, boot), its drivers
// (kernel modules and the driver of each device), its local accounts and
// groups, and its configuration (packages, services, timers, cron, firewall,
// a fixed list of sshd settings, mounts, a fixed list of kernel parameters).
// The result is an agentv1.InventorySnapshot; the agent sends it to the hub
// (internal/agent/inventory.go) and the hub keeps the latest one per server.
//
// What it reads is fixed in this package: /proc, /sys, /etc/passwd,
// /etc/group, the package databases, a small allowlist of configuration files,
// and read-only calls to systemctl, rpm and systemd-detect-virt with a
// timeout. Every file it opens goes through Collector.open, so a test can list
// them. It never reads /etc/shadow, /etc/gshadow, /etc/sudoers, private keys,
// the environment or the command line of any process, shell history, or a
// file outside that list, and it never keeps the password field of
// /etc/passwd or /etc/group, the arguments of a scheduled command, an
// assignment in a crontab, or a mount option that could hold a credential.
//
// A part that cannot be read becomes a note in its section ("partial" or
// "unavailable"); it never fails the snapshot. Lists are capped, and a
// snapshot larger than Collector.MaxBytes is cut (the section says so), so it
// always fits in one message of the agent port.
//
// It does not send anything, keep anything between calls, or decide who may
// see a snapshot: that is the agent's and the hub's. It does not read what
// needs root (DMI serial numbers on most machines, the lock state of an
// account, sudo rules, firewall rules, other users' crontabs); those are
// reported as needing root or the privilege grant of #46.
package inventory
