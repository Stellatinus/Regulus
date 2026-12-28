// Package doctor runs read-only self-diagnosis checks on a Regulus hub or
// agent machine (systemd units, root-helper socket, directory permissions,
// Docker runtime, database connectivity, PKI certificates and clock, and disk
// space) and reports each check as pass, warn, or fail with exact remediation
// commands. It never modifies the machine.
package doctor
