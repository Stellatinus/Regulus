package apt

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	cmdRootSim = "apt-get -s upgrade"
	optsLine   = "-q -y -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold -o DPkg::Lock::Timeout=120"
	onlyUp     = "--only-upgrade --no-remove install"
)

func simOne(name, old, new string) string {
	return "Inst " + name + " [" + old + "] (" + new + " Ubuntu:22.04/jammy-updates [amd64]) []\n"
}

func TestProtectedIsOnlyRegulus(t *testing.T) {
	for _, n := range []string{"regulus", "regulus:amd64", " regulus "} {
		if !Protected(n) {
			t.Errorf("%q must be protected", n)
		}
	}
	for _, n := range []string{"regulus-agent", "libregulus", "regulusx", ""} {
		if Protected(n) {
			t.Errorf("%q must not be protected", n)
		}
	}
}

func TestSelectedUpgradesOnlyTheChosenNames(t *testing.T) {
	install := "apt-get " + optsLine + " " + onlyUp + " libssl3 tzdata"
	sim := "apt-get -s -q " + onlyUp + " libssl3 tzdata"
	f := &fakeRunner{out: map[string]string{cmdList: ubuntuList, cmdHold: "", sim: simOne("libssl3", "1", "2") + simOne("tzdata", "1", "2"), install: "2 upgraded.\n"}}
	h := helperIn(t, f)
	if err := WriteRequest(h.Dir, Request{ID: "r1", Op: OpUpgradeSelected, Packages: []string{"tzdata", "libssl3", "tzdata"}}); err != nil {
		t.Fatal(err)
	}
	res, err := h.Apply(context.Background())
	if err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v (calls %v)", res, err, f.calls)
	}
	if !f.ran("apt-get -q -y") {
		t.Errorf("the install did not run: %v", f.calls)
	}
}

func TestSelectedRefusesWhatIsNotInTheReading(t *testing.T) {
	cases := map[string]struct {
		names []string
		hold  string
		code  string
	}{
		"not upgradable":      {[]string{"curl"}, "", CodeUnknownPackage},
		"not upgradable arch": {[]string{"curl:amd64"}, "", CodeUnknownPackage},
		"one bad of two":      {[]string{"libssl3", "curl"}, "", CodeUnknownPackage},
		"held":                {[]string{"libssl3"}, "libssl3\n", CodeUnknownPackage},
		"an option":           {[]string{"--force-yes"}, "", CodeUnknownPackage},
		"a shell":             {[]string{"libssl3;reboot"}, "", CodeUnknownPackage},
		"with a space":        {[]string{"libssl3 curl"}, "", CodeUnknownPackage},
		"a new package":       {[]string{"nginx"}, "", CodeUnknownPackage},
		"regulus":             {[]string{"regulus"}, "", CodeUnknownPackage},
		"regulus any arch":    {[]string{"regulus:arm64"}, "", CodeUnknownPackage},
		"nothing":             {nil, "", CodeNothingSelected},
		"too many":            {make([]string, MaxSelected+1), "", CodeInvalidRequest},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			list := ubuntuList + "regulus/stable 9 amd64 [upgradable from: 8]\n"
			f := &fakeRunner{out: map[string]string{cmdList: list, cmdHold: c.hold}}
			h := helperIn(t, f)
			if err := WriteRequest(h.Dir, Request{ID: "r1", Op: OpUpgradeSelected, Packages: c.names}); err != nil {
				t.Fatal(err)
			}
			res, err := h.Apply(context.Background())
			if err == nil || res.Outcome != OutcomeFailed || res.Code != c.code {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
			if f.ran("apt-get") {
				t.Errorf("apt-get ran for a refused request: %v", f.calls)
			}
		})
	}
}

func TestSelectedNeverInstallsOrRemoves(t *testing.T) {
	sim := "apt-get -s -q " + onlyUp + " libssl3"
	for name, simOut := range map[string]string{
		"new dependency": simOne("libssl3", "1", "2") + "Inst libnew (1 Ubuntu:22.04/jammy-updates [amd64])\n",
		"removal":        simOne("libssl3", "1", "2") + "Remv libold [1]\n",
		"regulus":        simOne("libssl3", "1", "2") + simOne("regulus", "1", "2"),
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeRunner{out: map[string]string{cmdList: ubuntuList, cmdHold: "", sim: simOut}}
			h := helperIn(t, f)
			if err := WriteRequest(h.Dir, Request{ID: "r1", Op: OpUpgradeSelected, Packages: []string{"libssl3"}}); err != nil {
				t.Fatal(err)
			}
			res, err := h.Apply(context.Background())
			if err == nil || res.Outcome != OutcomeFailed {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
			for _, c := range f.calls {
				if strings.HasPrefix(c, "apt-get -q -y") {
					t.Errorf("the real install ran: %s", c)
				}
			}
		})
	}
}

func TestOtherOperationsIgnoreRequestedNames(t *testing.T) {
	want := "apt-get " + optsLine + " upgrade"
	f := &fakeRunner{out: map[string]string{cmdRootSim: ubuntuSim, want: ""}}
	h := helperIn(t, f)
	if err := WriteRequest(h.Dir, Request{ID: "r1", Op: OpUpgrade, Packages: []string{"curl"}}); err != nil {
		t.Fatal(err)
	}
	if res, err := h.Apply(context.Background()); err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "curl") {
			t.Errorf("a name from the request reached a command: %s", c)
		}
	}
}

func TestSecurityUpgradeNeverIncludesRegulus(t *testing.T) {
	list := "Listing...\nregulus/jammy-security 2 amd64 [upgradable from: 1]\nlibssl3/jammy-security 2 amd64 [upgradable from: 1]\n"
	install := "apt-get " + optsLine + " " + onlyUp + " libssl3"
	f := &fakeRunner{out: map[string]string{cmdList: list, cmdHold: "", install: ""}}
	h := helperIn(t, f)
	ask(t, h, OpUpgradeSecurity)
	if res, err := h.Apply(context.Background()); err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v (calls %v)", res, err, f.calls)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "regulus") {
			t.Errorf("regulus reached a command: %s", c)
		}
	}
}

func TestUpgradeAllNeverUpgradesRegulus(t *testing.T) {
	sim := simOne("libssl3", "1", "2") + simOne("regulus", "1", "2") + simOne("tzdata", "1", "2")
	install := "apt-get " + optsLine + " " + onlyUp + " libssl3 tzdata"
	f := &fakeRunner{out: map[string]string{cmdRootSim: sim, install: ""}}
	h := helperIn(t, f)
	ask(t, h, OpUpgrade)
	if res, err := h.Apply(context.Background()); err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v (calls %v)", res, err, f.calls)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "regulus") || strings.HasSuffix(c, " upgrade") && strings.HasPrefix(c, "apt-get -q") {
			t.Errorf("the plain upgrade or regulus ran: %s", c)
		}
	}
	// Only regulus to upgrade: nothing runs.
	f = &fakeRunner{out: map[string]string{cmdRootSim: simOne("regulus", "1", "2")}}
	h = helperIn(t, f)
	ask(t, h, OpUpgrade)
	if res, err := h.Apply(context.Background()); err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if len(f.calls) != 1 {
		t.Errorf("commands = %v", f.calls)
	}
}

func TestUpgradeAllFailsClosedWithoutASimulation(t *testing.T) {
	f := &fakeRunner{out: map[string]string{}}
	h := helperIn(t, f)
	ask(t, h, OpUpgrade)
	if res, err := h.Apply(context.Background()); err == nil || res.Outcome != OutcomeFailed {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if f.ran("apt-get -q") {
		t.Errorf("an upgrade ran without a simulation: %v", f.calls)
	}
}

func TestObserveNeverOffersRegulus(t *testing.T) {
	sim := "Calculating upgrade...\n" + simOne("libssl3", "1", "2") + simOne("regulus", "1", "2")
	list := "Listing...\nlibssl3/jammy-security 2 amd64 [upgradable from: 1]\nregulus/jammy-updates 2 amd64 [upgradable from: 1]\n"
	f := &fakeRunner{out: map[string]string{cmdList: list, cmdHold: "", cmdSim: sim}}
	st, err := observer(t, f).Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Upgradable != 1 || len(st.Packages) != 1 || st.Packages[0].Name != "libssl3" || st.Held != 1 {
		t.Errorf("state = %+v", st)
	}
	// Without the simulation the list is used, with the same rule.
	f = &fakeRunner{out: map[string]string{cmdList: list, cmdHold: ""}}
	st, _ = observer(t, f).Observe(context.Background())
	if st.Upgradable != 1 || st.Packages[0].Name != "libssl3" {
		t.Errorf("state without the simulation = %+v", st)
	}
}

// statusRunner is a fake runner that also speaks apt's status descriptor.
type statusRunner struct {
	*fakeRunner
	lines []string
	mu    sync.Mutex
	args  [][]string
}

func (s *statusRunner) RunStatus(ctx context.Context, on func(string), name string, args ...string) ([]byte, error) {
	s.mu.Lock()
	s.args = append(s.args, append([]string{name}, args...))
	s.mu.Unlock()
	for _, l := range s.lines {
		on(l)
	}
	return []byte("2 upgraded\n"), nil
}

func TestParseStatusLine(t *testing.T) {
	for line, want := range map[string]StatusEvent{
		"pmstatus:libssl3:50.0000:Unpacking libssl3 (amd64)":               {Name: "libssl3"},
		"pmstatus:libssl3:25.0000:Preparing libssl3 (amd64)":               {Name: "libssl3"},
		"pmstatus:libssl3:75.0000:Configuring libssl3 (amd64)":             {Name: "libssl3"},
		"pmstatus:libssl3:100.0000:Installed libssl3 (amd64)":              {Name: "libssl3", Done: true},
		"pmstatus:libc6:i386:100.0000:Installed libc6 (i386)":              {Name: "libc6", Done: true},
		"pmstatus:openssh-server:60:Preparing to configure openssh-server": {Name: "openssh-server"},
	} {
		got, ok := ParseStatusLine(line)
		if !ok || got != want {
			t.Errorf("%q = %+v, %v; want %+v", line, got, ok, want)
		}
	}
	for _, line := range []string{"", "dlstatus:1:10.0:Downloading", "pmerror:x:1:boom", "pmconffile:/etc/x:1", "pmstatus:--bad:1:Unpacking x", "pmstatus:x:1:Removing x", "garbage"} {
		if _, ok := ParseStatusLine(line); ok {
			t.Errorf("%q must not be a package event", line)
		}
	}
}

func TestHelperAppendsProgress(t *testing.T) {
	sim := "apt-get -s -q " + onlyUp + " libssl3 tzdata"
	base := &fakeRunner{out: map[string]string{cmdList: ubuntuList, cmdHold: "", sim: simOne("libssl3", "1", "2") + simOne("tzdata", "1", "2")}}
	sr := &statusRunner{fakeRunner: base, lines: []string{
		"dlstatus:1:5.0:Downloading",
		"pmstatus:libssl3:0:Preparing libssl3 (amd64)",
		"pmstatus:libssl3:50:Unpacking libssl3 (amd64)",
		"pmstatus:libssl3:100:Installed libssl3 (amd64)",
		"pmstatus:tzdata:50:Unpacking tzdata (all)",
	}}
	h := Helper{Dir: filepath.Join(t.TempDir(), "apt-apply"), Run: sr}
	if err := os.MkdirAll(h.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := WriteRequest(h.Dir, Request{ID: "r9", Op: OpUpgradeSelected, Packages: []string{"libssl3", "tzdata"}}); err != nil {
		t.Fatal(err)
	}
	res, err := h.Apply(context.Background())
	if err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	p, ok := ReadProgress(h.Dir)
	if !ok || p.ID != "r9" || !p.Finished || p.Total != 2 || len(p.Done) != 1 || p.Done[0] != "libssl3" || p.Current != "" {
		t.Errorf("progress = %+v (ok %v)", p, ok)
	}
	if len(sr.args) != 1 || !strings.Contains(strings.Join(sr.args[0], " "), "APT::Status-Fd=3") {
		t.Fatalf("the status descriptor was not asked for: %v", sr.args)
	}
	if strings.Contains(strings.Join(sr.args[0], " "), "r9") {
		t.Errorf("the request id reached apt-get: %v", sr.args)
	}
}

func TestTrackerKeepsTheCurrentPackageAndBoundsTheList(t *testing.T) {
	dir := t.TempDir()
	tr := newTracker(dir, "r1", 3, func() time.Time { return time.Unix(1, 0).UTC() })
	tr.onStatus("pmstatus:a:10:Unpacking a (amd64)")
	if p, _ := ReadProgress(dir); p.Current != "a" || len(p.Done) != 0 || p.Total != 3 {
		t.Errorf("progress = %+v", p)
	}
	tr.onStatus("pmstatus:a:100:Installed a (amd64)")
	tr.onStatus("pmstatus:a:100:Installed a (amd64)") // a repeat is not counted twice
	if p, _ := ReadProgress(dir); p.Current != "" || len(p.Done) != 1 {
		t.Errorf("progress = %+v", p)
	}
	for i := 0; i < MaxProgressDone+20; i++ {
		tr.onStatus("pmstatus:p" + strings.Repeat("x", i%7) + string(rune('a'+i%26)) + string(rune('a'+i/26%26)) + ":100:Installed x (all)")
	}
	if p, _ := ReadProgress(dir); len(p.Done) > MaxProgressDone {
		t.Errorf("%d packages kept, at most %d", len(p.Done), MaxProgressDone)
	}
}
