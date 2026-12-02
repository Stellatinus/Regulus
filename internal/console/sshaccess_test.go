package console

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// fakeSSH is a node whose SSH access the hooks read and change.
type fakeSSH struct {
	on       bool
	problem  string
	switched []bool
	fail     error
	out      string
}

func (f *fakeSSH) state(context.Context) SSHState { return SSHState{Enabled: f.on, Problem: f.problem} }
func (f *fakeSSH) sw(_ context.Context, on bool) (string, error) {
	f.switched = append(f.switched, on)
	if f.fail != nil {
		return f.out, f.fail
	}
	f.on = on
	return f.out, nil
}

func sshHubModel(t *testing.T, f *fakeSSH) Model {
	t.Helper()
	m := New(Options{System: fakeSystem(), ConfigFile: "testdata/config.yaml", Version: "v0.3.0", Unicode: true,
		Hooks: Hooks{SSHState: f.state, SSHSwitch: f.sw}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = next.(Model)
	return settle(t, m, m.Init())
}

func TestHubConsoleTurnsSSHAccessOnAndOffAfterAsking(t *testing.T) {
	for _, lang := range []string{"en", "it"} {
		t.Run(lang, func(t *testing.T) {
			if lang == "it" {
				italian(t)
			}
			f := &fakeSSH{}
			m := sshHubModel(t, f)

			// The action is listed, with the state.
			m = sendKey(t, m, rune1('5'))
			body := strings.Join(m.actionsBody(), "\n")
			if !strings.Contains(body, T.ActSSH) || !strings.Contains(body, sshNow(SSHState{})) {
				t.Fatalf("the Actions tab does not show the SSH action and its state:\n%s", body)
			}

			// It asks first, naming the user, sudo and the hub.
			m = sendKey(t, m, rune1('s'))
			if m.confirm != "ssh-on" {
				t.Fatalf("confirm = %q", m.confirm)
			}
			ask := T.SSHAsk
			for _, want := range []string{"regulus-ssh", "sudo", "hub"} {
				if !strings.Contains(ask, want) {
					t.Errorf("the question %q does not name %q", ask, want)
				}
			}
			if !strings.Contains(m.View(), ask) {
				t.Error("the question is not on the screen")
			}
			m = sendKey(t, m, rune1('n'))
			if len(f.switched) != 0 {
				t.Fatal("changed without a yes")
			}

			m = sendKey(t, m, rune1('s'), rune1('y'))
			if len(f.switched) != 1 || !f.switched[0] || m.noticeIsErr || m.notice != T.MsgSSHOn {
				t.Fatalf("switched %v, notice %q", f.switched, m.notice)
			}
			if !m.ssh.Enabled {
				t.Error("the state was not read again")
			}
			if !strings.Contains(T.MsgSSHOn, "hub") {
				t.Error("the message must say the private key goes to the hub")
			}

			// Now the same key turns it off, after asking.
			m = sendKey(t, m, rune1('s'))
			if m.confirm != "ssh-off" {
				t.Fatalf("confirm = %q", m.confirm)
			}
			m = sendKey(t, m, rune1('y'))
			if len(f.switched) != 2 || f.switched[1] || m.notice != T.MsgSSHOff || m.ssh.Enabled {
				t.Fatalf("switched %v, notice %q, on %v", f.switched, m.notice, m.ssh.Enabled)
			}
		})
	}
}

func TestHubConsoleShowsWhyAChangeFailed(t *testing.T) {
	f := &fakeSSH{fail: errors.New("exit status 1"), out: "regulus: sshd is installed but not running"}
	m := sshHubModel(t, f)
	m = sendKey(t, m, rune1('s'), rune1('y'))
	if !m.noticeIsErr || !strings.Contains(m.notice, "sshd is installed but not running") {
		t.Errorf("notice = %q (error %v)", m.notice, m.noticeIsErr)
	}
	if m.ssh.Enabled {
		t.Error("it must stay off")
	}
}

func TestHubConsoleHidesSSHWithoutHooks(t *testing.T) {
	m := newModel(t, "testdata/config.yaml", true, 100, 30)
	for _, a := range m.actions() {
		if a.key == "s" {
			t.Fatal("the SSH action is listed without hooks")
		}
	}
	m = sendKey(t, m, rune1('s'))
	if m.confirm != "" {
		t.Error("s asked something without hooks")
	}
}

func TestHubConsoleWaitsForTheStateBeforeAsking(t *testing.T) {
	f := &fakeSSH{}
	m := New(Options{System: fakeSystem(), ConfigFile: "testdata/config.yaml", Unicode: true,
		Hooks: Hooks{SSHState: f.state, SSHSwitch: f.sw}})
	m = sendKey(t, m, rune1('s'))
	if m.confirm != "" || !m.noticeIsErr {
		t.Errorf("confirm %q, notice %q", m.confirm, m.notice)
	}
}

func TestAgentConsoleTurnsSSHAccessOnAndOff(t *testing.T) {
	f := &fakeSSH{problem: ""}
	m := NewAgent(AgentOptions{System: fakeAgentSystem("active", connectedLog), ConfigFile: agentConfig(t, enrolledDir(t)), Version: "v0.3.0", Unicode: true,
		SSHState: f.state, SSHSwitch: f.sw})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = settleAgent(t, next.(AgentModel), next.(AgentModel).Init())
	if !strings.Contains(m.View(), T.SSHLabel) || !strings.Contains(m.View(), sshNow(SSHState{})) {
		t.Fatalf("the status does not show SSH access:\n%s", m.View())
	}
	press := func(keys ...tea.KeyMsg) {
		for _, k := range keys {
			next, cmd := m.Update(k)
			m = settleAgent(t, next.(AgentModel), cmd)
		}
	}
	press(rune1('s'))
	if m.sshConfirm != "ssh-on" || !strings.Contains(m.View(), T.SSHAsk) {
		t.Fatalf("not asking: %q", m.sshConfirm)
	}
	press(rune1('n'))
	if len(f.switched) != 0 {
		t.Fatal("changed without a yes")
	}
	press(rune1('s'), rune1('y'))
	if len(f.switched) != 1 || !f.switched[0] || m.notice != T.MsgSSHOn || !m.ssh.Enabled {
		t.Fatalf("switched %v, notice %q", f.switched, m.notice)
	}
	press(rune1('s'), rune1('y'))
	if len(f.switched) != 2 || f.switched[1] || m.notice != T.MsgSSHOff {
		t.Fatalf("switched %v, notice %q", f.switched, m.notice)
	}
}

func TestAgentConsoleWithoutHooksHasNoSSH(t *testing.T) {
	m := NewAgent(AgentOptions{System: fakeAgentSystem("active", connectedLog), ConfigFile: agentConfig(t, enrolledDir(t)), Version: "v0.3.0"})
	m = settleAgent(t, m, m.collect())
	next, _ := m.Update(rune1('s'))
	if next.(AgentModel).sshConfirm != "" || strings.Contains(m.View(), T.SSHLabel) {
		t.Error("SSH access is offered without hooks")
	}
}
