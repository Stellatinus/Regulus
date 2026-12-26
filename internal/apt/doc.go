// Package apt reads the state of a machine's operating system packages and
// runs the fixed operations that change it (#451). It does what an
// administrator would do with apt on one server, and nothing else: it never
// installs a program that is not installed, never removes one, never touches
// the package named "regulus" (#683), and takes package names from a request
// only for the one operation that upgrades chosen packages, after checking each
// against its own reading.
//
// Two halves, like the update of Regulus itself (internal/update):
//
//   - Observe (observe.go, parse.go) runs as the agent's unprivileged user. It
//     reads "apt list --upgradable", a simulation ("apt-get -s upgrade", which
//     needs no root), the holds ("apt-mark showhold") and /var/run/reboot-required,
//     and returns a State. It changes nothing. UnattendedUpgrades
//     (unattended.go) says, the same way, whether the machine installs updates
//     by itself.
//   - Helper (helper.go, select.go, progress.go) is the root half. The agent
//     leaves a request that names one of four operations (apt.update,
//     apt.upgrade, apt.upgrade_security, apt.upgrade_selected); systemd starts
//     `regulus apt-apply`, which checks the name against that fixed list, runs
//     the command that belongs to it and writes a result. For
//     apt.upgrade_security the helper reads the list of security updates from
//     apt itself, as root. Only apt.upgrade_selected carries package names
//     (#711): each must look like a package name, be installed and upgradable
//     and not on hold in the helper's own reading, and a simulation of exactly
//     that install must add and remove nothing; one bad name refuses the whole
//     request. While an upgrade runs the helper appends the package apt is on
//     and the ones it finished to progress.json (#871), read from apt's status
//     file descriptor; it carries package names and nothing else.
//
// It does not restart the machine (the state only says a restart is required),
// does not upgrade the distribution release, and does not run on a system
// without apt (Observe says Supported=false). The agent side that uses it is
// internal/agent/apt.go, and the hub side is internal/hub/apt.go.
package apt
