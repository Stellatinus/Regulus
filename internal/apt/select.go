package apt

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// selectionError is a refusal of a chosen upgrade, with the code and the
// arguments of the result that says why.
type selectionError struct {
	code string
	msg  string
	kv   []string
}

func refuse(code, msg string, kv ...string) *selectionError {
	return &selectionError{code: code, msg: msg, kv: kv}
}

// A line of a simulation that removes a package:
//
//	Remv libfoo [1.0]
var removeLine = regexp.MustCompile(`^Remv (\S+)`)

// checkSelected validates the names a request carries and returns the ones to
// pass to apt-get. It trusts nothing in them: the request file is written by
// the agent's user, so each name must look like a package name, be installed
// and upgradable according to apt as the helper reads it now, not be on hold
// and not be the package that is never upgraded; and a simulation of exactly
// this install must neither add a new package nor remove one. The first
// problem refuses the whole request, so that "upgrade these" never becomes
// "upgrade some of these".
func (h Helper) checkSelected(ctx context.Context, requested []string) ([]string, *selectionError) {
	if len(requested) == 0 {
		return nil, refuse(CodeNothingSelected, "no package was chosen")
	}
	if len(requested) > MaxSelected {
		return nil, refuse(CodeInvalidRequest, "too many packages were chosen in one request")
	}
	run := h.runner()
	listOut, err := run.Run(ctx, "apt", "list", "--upgradable")
	if err != nil {
		return nil, refuse(CodeFailed, "apt list --upgradable failed", "op", OpUpgradeSelected, "detail", lastLine(string(listOut)))
	}
	holdOut, err := run.Run(ctx, "apt-mark", "showhold")
	if err != nil {
		return nil, refuse(CodeFailed, "apt-mark showhold failed", "op", OpUpgradeSelected, "detail", lastLine(string(holdOut)))
	}
	upgradable := map[string]string{}
	for _, u := range ParseUpgradable(string(listOut)) {
		if ValidName(u.Name) && !Protected(u.Name) {
			upgradable[u.Name] = u.Name
		}
	}
	held := map[string]bool{}
	for _, n := range ParseHolds(string(holdOut)) {
		held[n] = true
	}
	var names []string
	for _, n := range requested {
		base, _, _ := strings.Cut(n, ":")
		if !ValidName(n) || Protected(n) || held[n] || held[base] {
			return nil, refuse(CodeUnknownPackage, "a chosen package is not installed and upgradable on this machine", "package", clean(n, 80))
		}
		canonical, ok := upgradable[n]
		if !ok {
			canonical, ok = upgradable[base]
		}
		if !ok {
			return nil, refuse(CodeUnknownPackage, "a chosen package is not installed and upgradable on this machine", "package", clean(n, 80))
		}
		names = append(names, canonical)
	}
	names = sortedUnique(names)

	args := append([]string{"-s", "-q", "--only-upgrade", "--no-remove", "install"}, names...)
	simOut, err := run.Run(ctx, "apt-get", args...)
	if err != nil {
		return nil, refuse(CodeFailed, "apt-get could not simulate the chosen upgrade: "+err.Error(), "op", OpUpgradeSelected, "detail", lastLine(string(simOut)))
	}
	for _, p := range ParseSimulation(string(simOut)).Inst {
		if Protected(p.Name) {
			return nil, refuse(CodeUnknownPackage, "the chosen upgrade would also upgrade a package that is never upgraded here", "package", clean(p.Name, 80))
		}
		if p.Old == "" {
			return nil, refuse(CodeNeedsNew, "the chosen upgrade would need a new package, which is not installed here", "package", clean(p.Name, 80))
		}
	}
	for _, line := range strings.Split(string(simOut), "\n") {
		if m := removeLine.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil {
			return nil, refuse(CodeNeedsNew, fmt.Sprintf("the chosen upgrade would remove a package, which is not done here: %s", clean(m[1], 80)), "package", clean(m[1], 80))
		}
	}
	return names, nil
}

// upgradeNames simulates "apt-get upgrade" as root, to count what it would
// upgrade and to see whether the package that is never upgraded is among them.
// With it absent the result is (nil, total, nil): run the plain upgrade. With
// it present the names of the others are returned, to be upgraded by name. A
// simulation that fails is an error: without it nobody can say the rule holds,
// and an upgrade that cannot be simulated would not run either.
func (h Helper) upgradeNames(ctx context.Context) ([]string, int, error) {
	out, err := h.runner().Run(ctx, "apt-get", "-s", "upgrade")
	if err != nil {
		return nil, 0, fmt.Errorf("apt-get -s upgrade: %w: %s", err, lastLine(string(out)))
	}
	var names []string
	protected := false
	total := 0
	for _, p := range ParseSimulation(string(out)).Inst {
		if p.Old == "" {
			continue
		}
		total++
		if Protected(p.Name) {
			protected = true
			total--
			continue
		}
		if ValidName(p.Name) {
			names = append(names, p.Name)
		}
	}
	if !protected {
		return nil, total, nil
	}
	names = sortedUnique(names)
	if names == nil {
		names = []string{} // not nil: nil means "run the plain upgrade"
	}
	return names, total, nil
}
