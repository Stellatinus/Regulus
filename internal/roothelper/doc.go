// Package roothelper implements the unified Go root helper (#60) that runs
// privileged operations on a node over a local Unix domain socket with systemd
// socket activation and SO_PEERCRED peer-credential verification (ARCH-3, ARCH-4).
//
// It executes only a closed, levelled set of named operations with fixed
// arguments. Callers send IDs and operation names; the helper never accepts
// shell commands, arbitrary paths, package names, or repositories, and always
// re-checks signatures, trust anchors, and local policy itself.
package roothelper
