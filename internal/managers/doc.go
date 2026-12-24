// Package managers implements the common contract for system managers
// (docs/managers-and-apps.md, #409, #287): backend detection, the
// backend_changed safety rule, the closed root-helper operation registry with
// four guard levels, and the commit-confirmed automatic revert, which for now
// runs in the root helper and keeps its pending changes in memory.
//
// It does not implement individual backends (firewall, RAID, VPN, posture) or
// store persistent hub database state: those live in their own packages and
// hub storage.
package managers
