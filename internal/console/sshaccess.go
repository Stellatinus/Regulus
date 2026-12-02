package console

// sshaccess.go: SSH access of this node for the dashboard's terminal
// (docs/node-access.md, "Revision of 2026-12-02"). The console shows whether it
// is on and turns it on or off for THIS server by running
// `regulus node-access enable|disable` through hooks the command supplies; the
// work (a user, sshd's drop-in, sudo, the key) is internal/nodeaccess, as root.
// The hub's console and the agent's console share the state and the texts.

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// SSHState is what the console shows of SSH access.
type SSHState struct {
	// Enabled is true when the node turned it on.
	Enabled bool
	// Problem is set when it is on but not working, or cannot be read.
	Problem string
}

// sshStateMsg carries the state read in the background; sshDoneMsg the result
// of turning it on or off. kind is "ssh-on" or "ssh-off"; out is what the
// command printed.
type (
	sshStateMsg SSHState
	sshDoneMsg  struct {
		kind string
		out  string
		err  error
	}
)

// sshTimeout bounds enable and disable (useradd, sshd -t and a reload).
const sshTimeout = 90 * time.Second

func loadSSHState(read func(ctx context.Context) SSHState) tea.Cmd {
	if read == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return sshStateMsg(read(ctx))
	}
}

// switchSSH runs the hook that turns SSH access on or off.
func switchSSH(do func(ctx context.Context, on bool) (string, error), on bool) tea.Cmd {
	kind := "ssh-off"
	if on {
		kind = "ssh-on"
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), sshTimeout)
		defer cancel()
		out, err := do(ctx, on)
		return sshDoneMsg{kind: kind, out: out, err: err}
	}
}

// sshResult is the line shown when the work is done, and whether it is an error.
func sshResult(msg sshDoneMsg) (text string, isErr bool) {
	if msg.err != nil {
		reason := msg.err.Error()
		if msg.out != "" {
			reason = msg.out
		}
		return fmt.Sprintf(T.MsgSSHFailed, reason), true
	}
	if msg.kind == "ssh-on" {
		return T.MsgSSHOn, false
	}
	return T.MsgSSHOff, false
}

// sshNow is the "Now: on" text.
func sshNow(s SSHState) string {
	word := T.Off
	if s.Enabled {
		word = T.On
	}
	if s.Problem != "" {
		word += " (" + s.Problem + ")"
	}
	return fmt.Sprintf(T.SSHNow, word)
}

// sshAction describes the action of the Actions tab for the state.
func sshAction(s SSHState) (title, info string) {
	if s.Enabled {
		return T.ActSSHOff, T.ActSSHOffInfo
	}
	return T.ActSSH, T.ActSSHInfo
}
