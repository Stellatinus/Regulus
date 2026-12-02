// Package apt reads the state of a machine's operating system packages and
// runs the three fixed operations that change it (#451). It does what an
// administrator would do with apt on one server, and nothing else: it never
// installs a program that is not installed, never removes one, and never takes
// a package name from anyone.
//
// Two halves, like the update of Regulus itself (internal/update):
//
//   - Observe (observe.go, parse.go) runs as the agent's unprivileged user. It
//     reads "apt list --upgradable", a simulation ("apt-get -s upgrade", which
//     needs no root), the holds ("apt-mark showhold") and /var/run/reboot-required,
//     and returns a State. It changes nothing.
//   - Helper (helper.go) is the root half. The agent leaves a request that
//     names one of three operations (apt.update, apt.upgrade,
//     apt.upgrade_security) and nothing else; systemd starts `regulus
//     apt-apply`, which checks the name against that fixed list, runs the
//     command that belongs to it and writes a result. For apt.upgrade_security
//     the helper reads the list of security updates from apt itself, as root;
//     no name comes from the request.
//
// It does not restart the machine (the state only says a restart is required),
// does not upgrade the distribution release, and does not run on a system
// without apt (Observe says Supported=false). The agent side that uses it is
// internal/agent/apt.go, and the hub side is internal/hub/apt.go.
package apt
