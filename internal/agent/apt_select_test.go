package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/apt"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/update"
)

// takeRequest waits for the agent's request, takes it as the helper does and
// returns it.
func takeRequest(t *testing.T, dir string) apt.Request {
	t.Helper()
	path := filepath.Join(dir, "request.json")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil {
			_ = os.Remove(path)
			var req apt.Request
			if err := json.Unmarshal(b, &req); err != nil {
				t.Fatal(err)
			}
			return req
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the agent left no request")
	return apt.Request{}
}

func TestAptStateSaysTheAgentCanUpgradeChosenPackages(t *testing.T) {
	m := &aptMachine{}
	m.set(twoPending, twoSim)
	hub, conn := newAptHub(t)
	runAgent(t, conn, aptOptions(m, ""))
	if st := hub.nextApt(t, 5*time.Second); st == nil || !st.GetSelectable() {
		t.Fatalf("state = %v", st)
	}
}

func TestChosenPackagesGoToTheHelperAsAnOperationWithNames(t *testing.T) {
	m := &aptMachine{}
	m.set(twoPending, twoSim)
	dir := filepath.Join(t.TempDir(), "apt-apply")
	hub, conn := newAptHub(t)
	runAgent(t, conn, aptOptions(m, dir))
	if hub.nextApt(t, 5*time.Second) == nil {
		t.Fatal("no first state")
	}
	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_AptUpgrade{AptUpgrade: &agentv1.AptUpgrade{Packages: []string{"tzdata"}}}}
	req := takeRequest(t, dir)
	if req.Op != apt.OpUpgradeSelected || !slices.Equal(req.Packages, []string{"tzdata"}) {
		t.Fatalf("request = %+v", req)
	}
	_ = update.WriteControl(filepath.Join(dir, "result.json"), apt.Result{ID: req.ID, Op: req.Op, Outcome: apt.OutcomeDone}, 0o644)
	if r := hub.result(t); !r.GetSuccess() {
		t.Fatalf("result = %v", r)
	}
}

func TestChosenPackagesAreCheckedBeforeARequestIsLeft(t *testing.T) {
	m := &aptMachine{}
	m.set(twoPending, twoSim)
	dir := filepath.Join(t.TempDir(), "apt-apply")
	hub, conn := newAptHub(t)
	runAgent(t, conn, aptOptions(m, dir))
	for i, names := range [][]string{{"regulus"}, {"--force-yes"}, {"a b"}, {"tzdata;reboot"}} {
		hub.cmds <- &agentv1.Command{Id: "c", Kind: &agentv1.Command_AptUpgrade{AptUpgrade: &agentv1.AptUpgrade{Packages: names}}}
		if r := hub.result(t); r.GetSuccess() || r.GetError() == "" {
			t.Fatalf("case %d: result = %v", i, r)
		}
		if apt.RequestPending(dir) {
			t.Fatalf("case %d: a request was left for names %q", i, names)
		}
	}
}

func TestAptProgressReachesTheHub(t *testing.T) {
	m := &aptMachine{}
	m.set(twoPending, twoSim)
	dir := filepath.Join(t.TempDir(), "apt-apply")
	hub, conn := newAptHub(t)
	runAgent(t, conn, aptOptions(m, dir))
	if hub.nextApt(t, 5*time.Second) == nil {
		t.Fatal("no first state")
	}
	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_AptUpgrade{AptUpgrade: &agentv1.AptUpgrade{}}}
	req := takeRequest(t, dir)
	write := func(p apt.Progress) {
		p.ID = req.ID
		p.UpdatedAt = time.Now()
		if err := update.WriteControl(filepath.Join(dir, "progress.json"), p, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = update.WriteControl(filepath.Join(dir, "result.json"), apt.Result{ID: req.ID, Op: req.Op, Outcome: apt.OutcomeRunning}, 0o644)
	write(apt.Progress{Current: "libssl3", Total: 2})

	waitProgress := func(ok func(*agentv1.AptProgress) bool) *agentv1.AptProgress {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case hb := <-hub.heartbeats:
				if p := hb.GetAptProgress(); p != nil && ok(p) {
					return p
				}
			case <-deadline:
				t.Fatal("the progress never reached the hub")
				return nil
			}
		}
	}
	p := waitProgress(func(p *agentv1.AptProgress) bool { return p.GetCurrent() == "libssl3" })
	if p.GetTotal() != 2 || len(p.GetDone()) != 0 || p.GetFinished() {
		t.Errorf("progress = %v", p)
	}
	write(apt.Progress{Current: "tzdata", Done: []string{"libssl3"}, Total: 2})
	p = waitProgress(func(p *agentv1.AptProgress) bool { return p.GetCurrent() == "tzdata" })
	if !slices.Equal(p.GetDone(), []string{"libssl3"}) {
		t.Errorf("progress = %v", p)
	}
	write(apt.Progress{Done: []string{"libssl3", "tzdata"}, Total: 2, Finished: true})
	_ = update.WriteControl(filepath.Join(dir, "result.json"), apt.Result{ID: req.ID, Op: req.Op, Outcome: apt.OutcomeDone}, 0o644)
	p = waitProgress(func(p *agentv1.AptProgress) bool { return p.GetFinished() })
	if len(p.GetDone()) != 2 || p.GetCurrent() != "" {
		t.Errorf("final progress = %v", p)
	}
	if r := hub.result(t); !r.GetSuccess() {
		t.Fatalf("result = %v", r)
	}
}

func TestAProgressOfAnotherRequestIsIgnored(t *testing.T) {
	a := &agent{aptChanged: make(chan struct{}, 1)}
	dir := t.TempDir()
	_ = update.WriteControl(filepath.Join(dir, "progress.json"), apt.Progress{ID: "old", Current: "x"}, 0o644)
	a.readAptProgress(dir, "new")
	if a.aptProgress() != nil {
		t.Error("the progress of another request was taken")
	}
	_ = update.WriteControl(filepath.Join(dir, "progress.json"), apt.Progress{ID: "new", Current: "--bad", Done: []string{"ok", "a b"}}, 0o644)
	a.readAptProgress(dir, "new")
	if p := a.aptProgress(); p == nil || p.GetCurrent() != "" || !slices.Equal(p.GetDone(), []string{"ok"}) {
		t.Errorf("progress = %v", p)
	}
}
