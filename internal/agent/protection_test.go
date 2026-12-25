package agent

import (
	"context"
	"io/fs"
	"log/slog"
	"os/exec"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/managers"
)

// blockedProbe is a machine with only fail2ban, whose tool answers when
// release is closed and refuses the status to an unprivileged user.
type blockedProbe struct{ release chan struct{} }

func (p blockedProbe) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name != "fail2ban-client" {
		return nil, exec.ErrNotFound
	}
	<-p.release
	if args[0] == "--version" {
		return []byte("Fail2Ban v1.0.2\n"), nil
	}
	return nil, fs.ErrPermission
}
func (blockedProbe) ServiceActive(context.Context, string) bool { return true }
func (blockedProbe) StatModTime(string) (time.Time, error)      { return time.Time{}, fs.ErrNotExist }
func (blockedProbe) Now() time.Time                             { return time.Now() }

func TestProtectionReadingDoesNotHoldTheHeartbeat(t *testing.T) {
	release := make(chan struct{})
	a := &agent{log: slog.New(slog.DiscardHandler)}
	a.opts.Protection = ProtectionOptions{
		Enabled: true,
		Probe:   blockedProbe{release},
		Privileged: func(_ context.Context, m string) (managers.Report, bool) {
			return managers.Report{Manager: m, Backend: "fail2ban", State: managers.StateActive, ObservationJSON: `{"jails":["sshd"],"current_bans":1}`}, true
		},
	}
	// The tool is stuck: the heartbeat goes on without the states.
	if got := a.protectionForHeartbeat(); got != nil {
		t.Fatalf("states before the reading ended: %v", got)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	got := a.protectionForHeartbeat()
	for got == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		got = a.protectionForHeartbeat()
	}
	if len(got) != 5 {
		t.Fatalf("states = %v", got)
	}
	var obs string
	for _, m := range got {
		if m.GetManager() == "intrusion" {
			obs = m.GetObservationJson()
		}
	}
	if obs != `{"jails":["sshd"],"current_bans":1}` {
		t.Fatalf("the root helper's reading was not used: %q", obs)
	}
	// Sent once; again after a new connection.
	a.protectionSent(got)
	if again := a.protectionForHeartbeat(); again != nil {
		t.Fatalf("sent twice: %v", again)
	}
	a.resetProtectionReported()
	if len(a.protectionForHeartbeat()) != 5 {
		t.Fatal("not sent again after a reconnection")
	}
}

func TestProtectionIsOffByDefault(t *testing.T) {
	a := &agent{}
	if got := a.protectionForHeartbeat(); got != nil || a.protection.running {
		t.Fatalf("off, yet %v", got)
	}
}
