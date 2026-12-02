package apt

import (
	"slices"
	"testing"
)

// Output of "apt list --upgradable" on Ubuntu 22.04: the warning apt prints on
// standard error comes first, and two of the packages are offered from both
// -updates and -security.
const ubuntuList = `WARNING: apt does not have a stable CLI interface. Use with caution in scripts.

Listing...
libssl3/jammy-updates,jammy-security 3.0.2-0ubuntu1.18 amd64 [upgradable from: 3.0.2-0ubuntu1.15]
openssh-server/jammy-updates,jammy-security 1:8.9p1-3ubuntu0.10 amd64 [upgradable from: 1:8.9p1-3ubuntu0.7]
python3-urllib3/jammy-updates,jammy-updates 1.26.5-1~exp1ubuntu0.2 all [upgradable from: 1.26.5-1~exp1ubuntu0.1]
tzdata/jammy-updates 2024b-0ubuntu0.22.04.1 all [upgradable from: 2024a-0ubuntu0.22.04.1]
linux-generic/jammy-updates,jammy-security 5.15.0.125.121 amd64 [upgradable from: 5.15.0.122.119]
`

// Output of "apt list --upgradable" on Debian 12, where the security archive
// is a suite of its own (bookworm-security shows as stable-security).
const debianList = `Listing... Done
curl/stable-security 7.88.1-10+deb12u8 amd64 [upgradable from: 7.88.1-10+deb12u5]
libcurl4/stable-security 7.88.1-10+deb12u8 amd64 [upgradable from: 7.88.1-10+deb12u5]
tzdata/stable-updates 2024b-0+deb12u1 all [upgradable from: 2024a-0+deb12u1]
vim-tiny/stable 2:9.0.1378-2+deb12u2 amd64 [upgradable from: 2:9.0.1378-2]
`

func TestParseUpgradableUbuntu(t *testing.T) {
	list := ParseUpgradable(ubuntuList)
	if len(list) != 5 {
		t.Fatalf("parsed %d packages, want 5: %+v", len(list), list)
	}
	first := list[0]
	if first.Name != "libssl3" || first.New != "3.0.2-0ubuntu1.18" || first.Old != "3.0.2-0ubuntu1.15" {
		t.Errorf("first = %+v", first)
	}
	if !slices.Equal(first.Pockets, []string{"jammy-updates", "jammy-security"}) {
		t.Errorf("pockets = %v", first.Pockets)
	}
	// An epoch in the version is part of it.
	if list[1].New != "1:8.9p1-3ubuntu0.10" || list[1].Old != "1:8.9p1-3ubuntu0.7" {
		t.Errorf("epoch lost: %+v", list[1])
	}
	want := map[string]bool{"libssl3": true, "openssh-server": true, "python3-urllib3": false, "tzdata": false, "linux-generic": true}
	for _, u := range list {
		if u.Security() != want[u.Name] {
			t.Errorf("%s security = %v, want %v", u.Name, u.Security(), want[u.Name])
		}
	}
}

func TestParseUpgradableDebian(t *testing.T) {
	list := ParseUpgradable(debianList)
	if len(list) != 4 {
		t.Fatalf("parsed %d packages, want 4", len(list))
	}
	want := map[string]bool{"curl": true, "libcurl4": true, "tzdata": false, "vim-tiny": false}
	for _, u := range list {
		if u.Security() != want[u.Name] {
			t.Errorf("%s security = %v, want %v", u.Name, u.Security(), want[u.Name])
		}
	}
}

func TestSecuritySuites(t *testing.T) {
	for suite, want := range map[string]bool{
		"jammy-security":       true,
		"noble-security":       true,
		"stable-security":      true,
		"jammy-infra-security": true, // Ubuntu Pro (ESM)
		"jammy-apps-security":  true,
		"jammy-updates":        false,
		"jammy-backports":      false,
		"stable":               false,
		"security":             false, // not a pocket name apt prints
		"jammy-security-extra": false,
	} {
		if got := IsSecuritySuite(suite); got != want {
			t.Errorf("IsSecuritySuite(%q) = %v, want %v", suite, got, want)
		}
	}
}

// Output of "apt-get -s upgrade" on Ubuntu 22.04: a kept-back package, two
// upgrades from -security and one from -updates, and the " []" that apt
// prints after a package that breaks nothing.
const ubuntuSim = `NOTE: This is only a simulation!
      apt-get needs root privileges for real execution.
      Keep also in mind that locking is deactivated,
      so don't depend on the relevance to the real current situation!
Reading package lists...
Building dependency tree...
Reading state information...
Calculating upgrade...
The following packages have been kept back:
  linux-generic linux-headers-generic
  linux-image-generic
The following packages will be upgraded:
  libssl3 openssh-server tzdata
3 upgraded, 0 newly installed, 0 to remove and 3 not upgraded.
Inst libssl3 [3.0.2-0ubuntu1.15] (3.0.2-0ubuntu1.18 Ubuntu:22.04/jammy-updates, Ubuntu:22.04/jammy-security [amd64]) []
Inst openssh-server [1:8.9p1-3ubuntu0.7] (1:8.9p1-3ubuntu0.10 Ubuntu:22.04/jammy-updates, Ubuntu:22.04/jammy-security [amd64])
Inst tzdata [2024a-0ubuntu0.22.04.1] (2024b-0ubuntu0.22.04.1 Ubuntu:22.04/jammy-updates [all])
Conf libssl3 (3.0.2-0ubuntu1.18 Ubuntu:22.04/jammy-updates, Ubuntu:22.04/jammy-security [amd64])
Conf openssh-server (1:8.9p1-3ubuntu0.10 Ubuntu:22.04/jammy-updates, Ubuntu:22.04/jammy-security [amd64])
Conf tzdata (2024b-0ubuntu0.22.04.1 Ubuntu:22.04/jammy-updates [all])
`

const debianSim = `NOTE: This is only a simulation!
Reading package lists...
Building dependency tree...
Reading state information...
Calculating upgrade...
The following packages will be upgraded:
  curl libcurl4 tzdata
3 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.
Inst libcurl4 [7.88.1-10+deb12u5] (7.88.1-10+deb12u8 Debian-Security:12/stable-security [amd64])
Inst curl [7.88.1-10+deb12u5] (7.88.1-10+deb12u8 Debian-Security:12/stable-security [amd64])
Inst tzdata [2024a-0+deb12u1] (2024b-0+deb12u1 Debian:12.7/stable-updates [all])
Conf libcurl4 (7.88.1-10+deb12u8 Debian-Security:12/stable-security [amd64])
`

func TestParseSimulationUbuntu(t *testing.T) {
	sim := ParseSimulation(ubuntuSim)
	if len(sim.Inst) != 3 {
		t.Fatalf("Inst = %d, want 3: %+v", len(sim.Inst), sim.Inst)
	}
	if !slices.Equal(sim.KeptBack, []string{"linux-generic", "linux-headers-generic", "linux-image-generic"}) {
		t.Errorf("kept back = %v", sim.KeptBack)
	}
	got := map[string]bool{}
	for _, p := range sim.Inst {
		got[p.Name] = p.Security()
	}
	if !got["libssl3"] || !got["openssh-server"] || got["tzdata"] {
		t.Errorf("security = %v", got)
	}
	if p := sim.Inst[0]; p.Old != "3.0.2-0ubuntu1.15" || p.New != "3.0.2-0ubuntu1.18" || !slices.Equal(p.Suites, []string{"jammy-updates", "jammy-security"}) {
		t.Errorf("first = %+v", p)
	}
	// "Conf" lines repeat the packages: they are not counted again.
	if len(sim.Inst) != 3 {
		t.Errorf("Conf lines were counted")
	}
}

func TestParseSimulationDebian(t *testing.T) {
	sim := ParseSimulation(debianSim)
	if len(sim.Inst) != 3 || len(sim.KeptBack) != 0 {
		t.Fatalf("sim = %+v", sim)
	}
	for _, p := range sim.Inst {
		want := p.Name != "tzdata"
		if p.Security() != want {
			t.Errorf("%s security = %v, want %v (suites %v)", p.Name, p.Security(), want, p.Suites)
		}
	}
}

func TestParseSimulationNewPackage(t *testing.T) {
	sim := ParseSimulation("Inst brand-new (1.0 Debian:12/stable [amd64])\n")
	if len(sim.Inst) != 1 || sim.Inst[0].Old != "" || sim.Inst[0].New != "1.0" {
		t.Fatalf("sim = %+v", sim)
	}
}

func TestParseHolds(t *testing.T) {
	got := ParseHolds("linux-image-generic\nnginx\n\n")
	if !slices.Equal(got, []string{"linux-image-generic", "nginx"}) {
		t.Errorf("holds = %v", got)
	}
	if got := ParseHolds("E: something went wrong here\n"); len(got) != 0 {
		t.Errorf("an error line was taken for holds: %v", got)
	}
}

func TestValidName(t *testing.T) {
	for _, ok := range []string{"libssl3", "g++", "libc6:i386", "python3.11-minimal", "0ad"} {
		if !ValidName(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "-o", "--force-yes", "a b", "a;b", "$(id)", "Foo", "a/b", "..", ".hidden", "x\nreboot"} {
		if ValidName(bad) {
			t.Errorf("%q should be refused", bad)
		}
	}
}
