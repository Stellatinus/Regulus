package apt

import (
	"regexp"
	"sort"
	"strings"
)

// Upgradable is one line of "apt list --upgradable".
type Upgradable struct {
	Name string
	Old  string
	New  string
	// Pockets are the suites the new version is offered from, for example
	// "jammy-updates" and "jammy-security".
	Pockets []string
}

// Security reports whether the new version comes from a security pocket: a
// suite named "-security" (Ubuntu's jammy-security and its ESM pockets
// jammy-infra-security and jammy-apps-security, Debian's bookworm-security).
func (u Upgradable) Security() bool {
	for _, p := range u.Pockets {
		if IsSecuritySuite(p) {
			return true
		}
	}
	return false
}

// IsSecuritySuite reports whether a suite name is a security pocket.
func IsSecuritySuite(suite string) bool {
	return strings.HasSuffix(strings.TrimSpace(suite), "-security")
}

// A line of "apt list --upgradable":
//
//	libssl3/jammy-updates,jammy-security 3.0.2-0ubuntu1.18 amd64 [upgradable from: 3.0.2-0ubuntu1.15]
var upgradableLine = regexp.MustCompile(`^([^/\s]+)/(\S+)\s+(\S+)\s+\S+\s+\[upgradable from: ([^\]]+)\]\s*$`)

// ParseUpgradable reads the output of "apt list --upgradable". Lines that are
// not packages ("Listing... Done", the warning apt prints about its unstable
// command line, blank lines) are ignored.
func ParseUpgradable(out string) []Upgradable {
	var list []Upgradable
	for _, line := range strings.Split(out, "\n") {
		m := upgradableLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			continue
		}
		list = append(list, Upgradable{Name: m[1], New: m[3], Old: strings.TrimSpace(m[4]), Pockets: strings.Split(m[2], ",")})
	}
	return list
}

// SimPackage is one "Inst" line of a simulation: a package that would be
// installed or upgraded.
type SimPackage struct {
	Name string
	// Old is empty for a package that is not installed yet.
	Old string
	New string
	// Suites are the suites of the origins of the new version, for example
	// "jammy-updates" and "jammy-security", from entries such as
	// "Ubuntu:22.04/jammy-security".
	Suites []string
}

// Security reports whether the new version is offered from a security pocket.
func (p SimPackage) Security() bool {
	for _, s := range p.Suites {
		if IsSecuritySuite(s) {
			return true
		}
	}
	return false
}

// Simulation is what "apt-get -s upgrade" says it would do.
type Simulation struct {
	// Inst are the packages it would upgrade (or install).
	Inst []SimPackage
	// KeptBack are the packages it would leave as they are because upgrading
	// them needs a new package or the removal of one.
	KeptBack []string
}

// An "Inst" line of a simulation:
//
//	Inst libssl3 [3.0.2-0ubuntu1.15] (3.0.2-0ubuntu1.18 Ubuntu:22.04/jammy-updates, Ubuntu:22.04/jammy-security [amd64]) []
//	Inst foo (1.0 Debian:12/stable [amd64])
var instLine = regexp.MustCompile(`^Inst (\S+)(?: \[([^\]]+)\])? \((\S+) ([^)]*)\)`)

// ParseSimulation reads the output of "apt-get -s upgrade".
func ParseSimulation(out string) Simulation {
	var sim Simulation
	inKept := false
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.HasPrefix(line, "The following packages have been kept back:") {
			inKept = true
			continue
		}
		if inKept {
			// The names are indented; the first line that is not ends the list.
			if strings.HasPrefix(line, " ") {
				sim.KeptBack = append(sim.KeptBack, strings.Fields(line)...)
				continue
			}
			inKept = false
		}
		m := instLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		p := SimPackage{Name: m[1], Old: m[2], New: m[3]}
		// "Ubuntu:22.04/jammy-updates, Ubuntu:22.04/jammy-security [amd64]": the
		// last bracket is the architecture.
		origins := m[4]
		if i := strings.LastIndex(origins, " ["); i >= 0 {
			origins = origins[:i]
		}
		for _, o := range strings.Split(origins, ",") {
			o = strings.TrimSpace(o)
			if i := strings.LastIndex(o, "/"); i >= 0 {
				p.Suites = append(p.Suites, o[i+1:])
			}
		}
		sim.Inst = append(sim.Inst, p)
	}
	return sim
}

// ParseHolds reads the output of "apt-mark showhold": one package a line.
func ParseHolds(out string) []string {
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) == 1 {
			names = append(names, f[0])
		}
	}
	return names
}

// validName is what a Debian package name can look like (policy 5.6.1), plus
// the ":arch" apt adds for a foreign architecture. The helper checks every name
// it passes to apt-get against it, though they come from apt and not from a
// request.
var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9+.\-]*(:[a-z0-9\-]+)?$`)

// ValidName reports whether s is usable as a package name on a command line.
func ValidName(s string) bool { return len(s) <= 200 && validName.MatchString(s) }

func sortedUnique(names []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}
