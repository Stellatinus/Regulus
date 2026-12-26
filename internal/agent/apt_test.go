package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/CodexCircle/Regulus/internal/apt"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/update"
)

// aptMachine is a pretend machine: the commands apt would be asked, answered
// from a state a test changes.
type aptMachine struct {
	mu    sync.Mutex
	list  string
	sim   string
	holds string
}

func (m *aptMachine) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	line := strings.Join(append([]string{name}, args...), " ")
	switch line {
	case "apt list --upgradable":
		return []byte(m.list), nil
	case "apt-mark showhold":
		return []byte(m.holds), nil
	case "apt-get -s -o Debug::NoLocking=true upgrade":
		return []byte(m.sim), nil
	}
	return nil, fmt.Errorf("unexpected command %q", line)
}

func (m *aptMachine) set(list, sim string) {
	m.mu.Lock()
	m.list, m.sim = list, sim
	m.mu.Unlock()
}

const (
	twoPending = "Listing...\nlibssl3/jammy-updates,jammy-security 2 amd64 [upgradable from: 1]\ntzdata/jammy-updates 2 all [upgradable from: 1]\n"
	twoSim     = "Inst libssl3 [1] (2 Ubuntu:22.04/jammy-updates, Ubuntu:22.04/jammy-security [amd64])\nInst tzdata [1] (2 Ubuntu:22.04/jammy-updates [all])\n"
	nonePend   = "Listing... Done\n"
)

func (m *aptMachine) observer() apt.Observer {
	dir := os.TempDir()
	return apt.Observer{
		Run:        m,
		LookPath:   func(string) (string, error) { return "/usr/bin/apt", nil },
		RebootFile: filepath.Join(dir, "regulus-test-no-such-reboot-file"),
		StampFile:  filepath.Join(dir, "regulus-test-no-such-stamp"),
		ListsDir:   filepath.Join(dir, "regulus-test-no-such-lists"),
	}
}

// fakeHelper plays the root helper: it takes request.json, runs "the
// operation" through fn and writes the result, as `regulus apt-apply` does.
func fakeHelper(t *testing.T, dir string, fn func(op string) apt.Result) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		for ctx.Err() == nil {
			time.Sleep(5 * time.Millisecond)
			if !apt.RequestPending(dir) {
				continue
			}
			req := filepath.Join(dir, "request.json")
			b, err := os.ReadFile(req)
			if err != nil {
				continue
			}
			_ = os.Remove(req)
			// {"id":"…","op":"…",…}
			id := between(string(b), `"id":"`, `"`)
			op := between(string(b), `"op":"`, `"`)
			res := fn(op)
			res.ID, res.Op = id, op
			_ = writeFakeResult(dir, res)
		}
	}()
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	if j := strings.Index(s, b); j >= 0 {
		return s[:j]
	}
	return s
}

func writeFakeResult(dir string, res apt.Result) error {
	// The same file the real helper writes, through the same package function.
	return update.WriteControl(filepath.Join(dir, "result.json"), res, 0o644)
}

// serveApt runs a hub that records the heartbeats and the command results and
// sends the commands it is given.
type aptHub struct {
	heartbeats chan *agentv1.Heartbeat
	results    chan *agentv1.CommandResult
	cmds       chan *agentv1.Command
}

func newAptHub(t *testing.T) (*aptHub, *grpc.ClientConn) {
	h := &aptHub{heartbeats: make(chan *agentv1.Heartbeat, 64), results: make(chan *agentv1.CommandResult, 8), cmds: make(chan *agentv1.Command, 8)}
	conn := newFakeHub(t, func(_ int, stream grpc.BidiStreamingServer[agentv1.AgentMessage, agentv1.HubMessage]) error {
		if _, err := stream.Recv(); err != nil {
			return err
		}
		if err := stream.Send(welcome("a", 30*time.Millisecond, time.Hour)); err != nil {
			return err
		}
		go func() {
			for cmd := range h.cmds {
				_ = stream.Send(&agentv1.HubMessage{Payload: &agentv1.HubMessage_Command{Command: cmd}})
			}
		}()
		for {
			msg, err := stream.Recv()
			if err != nil {
				return nil
			}
			switch p := msg.GetPayload().(type) {
			case *agentv1.AgentMessage_Heartbeat:
				h.heartbeats <- p.Heartbeat
			case *agentv1.AgentMessage_CommandResult:
				h.results <- p.CommandResult
			}
		}
	})
	return h, conn
}

func (h *aptHub) nextApt(t *testing.T, within time.Duration) *agentv1.AptState {
	t.Helper()
	deadline := time.After(within)
	for {
		select {
		case hb := <-h.heartbeats:
			if hb.GetApt() != nil {
				return hb.GetApt()
			}
		case <-deadline:
			return nil
		}
	}
}

func (h *aptHub) result(t *testing.T) *agentv1.CommandResult {
	t.Helper()
	select {
	case r := <-h.results:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no command result")
		return nil
	}
}

func aptOptions(m *aptMachine, dir string) Options {
	o := opts()
	o.Apt = AptOptions{Enabled: true, Dir: dir, Observer: m.observer(), Interval: time.Hour, Poll: 5 * time.Millisecond, PickupTimeout: 300 * time.Millisecond}
	return o
}

func TestHeartbeatCarriesTheAptStateOnlyWhenItChanged(t *testing.T) {
	m := &aptMachine{}
	m.set(twoPending, twoSim)
	hub, conn := newAptHub(t)
	runAgent(t, conn, aptOptions(m, ""))

	first := hub.nextApt(t, 5*time.Second)
	if first == nil || !first.GetSupported() || first.GetUpgradable() != 2 || first.GetSecurity() != 1 {
		t.Fatalf("first state = %v", first)
	}
	if p := first.GetPackages()[0]; p.GetName() != "libssl3" || !p.GetSecurity() || p.GetOldVersion() != "1" || p.GetNewVersion() != "2" {
		t.Errorf("first package = %v", p)
	}
	// Heartbeats every 30 ms, and none of the next ones repeats the state.
	deadline := time.After(300 * time.Millisecond)
	beats := 0
loop:
	for {
		select {
		case hb := <-hub.heartbeats:
			beats++
			if hb.GetApt() != nil {
				t.Fatal("an unchanged state was sent again")
			}
		case <-deadline:
			break loop
		}
	}
	if beats < 3 {
		t.Errorf("only %d heartbeats", beats)
	}
}

func TestAptStateIsSentAgainAfterAReconnection(t *testing.T) {
	m := &aptMachine{}
	m.set(twoPending, twoSim)
	conns := 0
	states := make(chan *agentv1.AptState, 4)
	conn := newFakeHub(t, func(n int, stream grpc.BidiStreamingServer[agentv1.AgentMessage, agentv1.HubMessage]) error {
		if _, err := stream.Recv(); err != nil {
			return err
		}
		conns = n
		if err := stream.Send(welcome("a", 20*time.Millisecond, time.Hour)); err != nil {
			return err
		}
		for {
			msg, err := stream.Recv()
			if err != nil {
				return nil
			}
			if hb := msg.GetHeartbeat(); hb != nil && hb.GetApt() != nil {
				states <- hb.GetApt()
				if n == 1 {
					return errors.New("drop the first connection")
				}
			}
		}
	})
	runAgent(t, conn, aptOptions(m, ""))
	for i := range 2 {
		select {
		case <-states:
		case <-time.After(5 * time.Second):
			t.Fatalf("state %d never arrived (connections: %d)", i+1, conns)
		}
	}
}

func TestAptRefreshCommandGoesThroughTheHelper(t *testing.T) {
	m := &aptMachine{}
	m.set(twoPending, twoSim)
	dir := filepath.Join(t.TempDir(), "apt-apply")
	var ops []string
	var mu sync.Mutex
	fakeHelper(t, dir, func(op string) apt.Result {
		mu.Lock()
		ops = append(ops, op)
		mu.Unlock()
		// The upgrade installs everything; the refresh changes nothing here.
		if op == apt.OpUpgrade {
			m.set(nonePend, "")
		}
		return apt.Result{Outcome: apt.OutcomeDone, Message: op + " finished"}
	})
	hub, conn := newAptHub(t)
	runAgent(t, conn, aptOptions(m, dir))
	if hub.nextApt(t, 5*time.Second) == nil {
		t.Fatal("no first state")
	}

	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_AptRefresh{AptRefresh: &agentv1.AptRefresh{}}}
	if r := hub.result(t); r.GetCommandId() != "c1" || !r.GetSuccess() {
		t.Fatalf("refresh result = %v", r)
	}
	hub.cmds <- &agentv1.Command{Id: "c2", Kind: &agentv1.Command_AptUpgrade{AptUpgrade: &agentv1.AptUpgrade{}}}
	if r := hub.result(t); r.GetCommandId() != "c2" || !r.GetSuccess() {
		t.Fatalf("upgrade result = %v", r)
	}
	hub.cmds <- &agentv1.Command{Id: "c3", Kind: &agentv1.Command_AptUpgrade{AptUpgrade: &agentv1.AptUpgrade{SecurityOnly: true}}}
	if r := hub.result(t); !r.GetSuccess() {
		t.Fatalf("security upgrade result = %v", r)
	}
	mu.Lock()
	got := strings.Join(ops, ",")
	mu.Unlock()
	if got != "apt.update,apt.upgrade,apt.upgrade_security" {
		t.Errorf("the helper was asked for %s", got)
	}
	// The state read after the upgrade says nothing is left, and it reached the hub.
	deadline := time.After(5 * time.Second)
	for {
		select {
		case hb := <-hub.heartbeats:
			if a := hb.GetApt(); a != nil && a.GetUpgradable() == 0 {
				return
			}
		case <-deadline:
			t.Fatal("the hub never got the state after the upgrade")
		}
	}
}

func TestAptCommandFailureIsReported(t *testing.T) {
	m := &aptMachine{}
	m.set(twoPending, twoSim)
	dir := filepath.Join(t.TempDir(), "apt-apply")
	fakeHelper(t, dir, func(string) apt.Result {
		return apt.Result{Outcome: apt.OutcomeFailed, Message: "apt.update failed: exit status 100", Code: apt.CodeFailed, Args: map[string]string{"detail": "E: Failed to fetch"}}
	})
	hub, conn := newAptHub(t)
	runAgent(t, conn, aptOptions(m, dir))
	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_AptRefresh{AptRefresh: &agentv1.AptRefresh{}}}
	r := hub.result(t)
	if r.GetSuccess() || !strings.Contains(r.GetError(), "E: Failed to fetch") {
		t.Fatalf("result = %v", r)
	}
}

func TestAptCommandWithoutAHelper(t *testing.T) {
	m := &aptMachine{}
	m.set(twoPending, twoSim)

	// An agent with no directory for the helper reports, and refuses.
	hub, conn := newAptHub(t)
	runAgent(t, conn, aptOptions(m, ""))
	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_AptRefresh{AptRefresh: &agentv1.AptRefresh{}}}
	if r := hub.result(t); r.GetSuccess() || !strings.Contains(r.GetError(), "not set up") {
		t.Fatalf("result = %v", r)
	}

	// An agent whose unit is not enabled: the request is not taken, and it is
	// withdrawn, so that it does not run an hour later when the unit appears.
	dir := filepath.Join(t.TempDir(), "apt-apply")
	hub2, conn2 := newAptHub(t)
	runAgent(t, conn2, aptOptions(m, dir))
	hub2.cmds <- &agentv1.Command{Id: "c2", Kind: &agentv1.Command_AptUpgrade{AptUpgrade: &agentv1.AptUpgrade{}}}
	r := hub2.result(t)
	if r.GetSuccess() || !strings.Contains(r.GetError(), "did not take the request") {
		t.Fatalf("result = %v", r)
	}
	if apt.RequestPending(dir) {
		t.Error("the request that nobody took was left in place")
	}
}

func TestAptCommandOnAMachineWithoutApt(t *testing.T) {
	o := opts()
	o.Apt = AptOptions{Enabled: true, Dir: t.TempDir(), Interval: time.Hour, Observer: apt.Observer{
		Run: &aptMachine{}, LookPath: func(string) (string, error) { return "", errors.New("not found") },
	}}
	hub, conn := newAptHub(t)
	runAgent(t, conn, o)
	st := hub.nextApt(t, 5*time.Second)
	if st == nil || st.GetSupported() || st.GetUpgradable() != 0 {
		t.Fatalf("state = %v", st)
	}
	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_AptRefresh{AptRefresh: &agentv1.AptRefresh{}}}
	if r := hub.result(t); r.GetSuccess() || !strings.Contains(r.GetError(), "no apt") {
		t.Fatalf("result = %v", r)
	}
}

func TestAptOffByDefault(t *testing.T) {
	hub, conn := newAptHub(t)
	runAgent(t, conn, opts())
	if st := hub.nextApt(t, 300*time.Millisecond); st != nil {
		t.Fatalf("an agent with no apt options sent a state: %v", st)
	}
	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_AptRefresh{AptRefresh: &agentv1.AptRefresh{}}}
	if r := hub.result(t); r.GetSuccess() {
		t.Fatalf("result = %v", r)
	}
}

// The security facts go with a heartbeat once they are read, and are not
// repeated while they do not change (#1115).
func TestHeartbeatCarriesTheSecurityFacts(t *testing.T) {
	m := &aptMachine{}
	m.set(twoPending, twoSim)
	o := aptOptions(m, "")
	o.Apt.Observer.Root = t.TempDir() // no unattended-upgrades here
	hub, conn := newAptHub(t)
	runAgent(t, conn, o)

	seen := 0
	deadline := time.After(500 * time.Millisecond)
	for {
		select {
		case hb := <-hub.heartbeats:
			if f := hb.GetSecurityFacts(); f != nil {
				seen++
				if f.UnattendedUpgrades == nil || f.GetUnattendedUpgrades() {
					t.Fatalf("facts = %v, want unattended_upgrades false", f)
				}
			}
		case <-deadline:
			if seen != 1 {
				t.Fatalf("the facts were sent %d times, want once", seen)
			}
			return
		}
	}
}
