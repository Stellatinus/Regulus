package console

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
)

// enrolledDir writes the credentials of an enrolled agent the way Enroll
// does, with a certificate that ends on 2027-02-01.
func enrolledDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "agent-data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "agent-7f3a"},
		NotBefore:    fixedNow.Add(-time.Hour),
		NotAfter:     time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	write := func(name, typ string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: b}), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("agent.key", "EC PRIVATE KEY", keyDER)
	write("agent.crt", "CERTIFICATE", der)
	write("ca.crt", "CERTIFICATE", der)
	return dir
}

func agentConfig(t *testing.T, dataDir string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agent.yaml")
	if err := os.WriteFile(path, []byte("hub: hub.example:8443\ndata_dir: "+dataDir+"\nupdates: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func fakeAgentSystem(state string, logs []string) AgentSystem {
	return AgentSystem{
		Getenv:       func(string) string { return "" },
		Now:          func() time.Time { return fixedNow },
		Hostname:     func() (string, error) { return "web2", nil },
		ServiceState: func(context.Context) string { return state },
		Logs: func(context.Context, int) ([]string, error) {
			if logs == nil {
				return nil, errors.New("no journal")
			}
			return logs, nil
		},
	}
}

var connectedLog = []string{
	`time=2026-10-25T11:58:01Z level=INFO msg="starting agent" version=v0.3.0`,
	`time=2026-10-25T11:58:02Z level=INFO msg="connected to the hub" agent=agent-7f3a protocol_version=1`,
}

// stableAgentPaths replaces the temporary paths of a test in a screen or in
// the text output, so that the golden files do not depend on them.
func stableAgentPaths(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		switch {
		case strings.Contains(l, "agent-data"):
			lines[i] = l[:strings.Index(l, "/")] + "/var/lib/regulus-agent"
		case strings.HasSuffix(l, "agent.yaml"):
			lines[i] = l[:strings.Index(l, "/")] + "/etc/regulus/agent.yaml"
		}
	}
	return strings.Join(lines, "\n")
}

func TestRole(t *testing.T) {
	read := func(s string, err error) func(string) ([]byte, error) {
		return func(p string) ([]byte, error) {
			if p != RoleFile {
				t.Errorf("read %s, want %s", p, RoleFile)
			}
			return []byte(s), err
		}
	}
	for _, tc := range []struct {
		name string
		read func(string) ([]byte, error)
		want string
	}{
		{"agent", read("agent\n", nil), RoleAgent},
		{"no file is a hub", read("", os.ErrNotExist), RoleHub},
		{"another word is a hub", read("hub\n", nil), RoleHub},
	} {
		if got := Role(tc.read); got != tc.want {
			t.Errorf("%s: role %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestLinkFromLog(t *testing.T) {
	with := func(extra string) []string { return append(append([]string{}, connectedLog...), extra) }
	for _, tc := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"connected", connectedLog, LinkConnected},
		{"lost after connected", with(`level=WARN msg="connection to the hub lost" err="eof"`), LinkRetrying},
		{"connected again after a loss", append([]string{`level=WARN msg="connection to the hub lost"`}, connectedLog...), LinkConnected},
		{"hub CA mismatch", with(`level=ERROR msg="hub CA mismatch: the endpoint answered with a different CA than the pinned hub; refusing to connect"`), LinkMismatch},
		{"raw CA mismatch error", with(`level=WARN msg="connection to the hub lost" err="` + pki.ErrHubCAMismatch.Error() + `"`), LinkMismatch},
		{"connected after mismatch", append([]string{`level=ERROR msg="hub CA mismatch"`}, connectedLog...), LinkConnected},
		{"cloned identity", with(`level=WARN msg="the hub has another connection with this agent's identity (a cloned machine?); waiting"`), LinkRetrying},
		{"rejected", with(`level=ERROR msg="the hub does not accept this agent: it was revoked"`), LinkRejected},
		{"nothing to say", []string{`level=INFO msg="starting agent"`}, LinkUnknown},
	} {
		if got := linkFromLog(tc.lines); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCollectAgent(t *testing.T) {
	dir := enrolledDir(t)
	cfg := agentConfig(t, dir)

	snap := CollectAgent(t.Context(), fakeAgentSystem("active", connectedLog), cfg, "v0.3.0")
	if !snap.Running || snap.Link != LinkConnected || !snap.Enrolled || snap.AgentID != "agent-7f3a" || snap.Hub != "hub.example:8443" || snap.Problem != "" {
		t.Errorf("working agent: %+v", snap)
	}
	if got := snap.CertNotAfter.UTC().Format(time.DateOnly); got != "2027-02-01" {
		t.Errorf("certificate end %s", got)
	}

	snap = CollectAgent(t.Context(), fakeAgentSystem("inactive", connectedLog), cfg, "v0.3.0")
	if snap.Running || snap.Link != LinkStopped {
		t.Errorf("stopped agent: %+v", snap)
	}

	snap = CollectAgent(t.Context(), fakeAgentSystem("active", nil), cfg, "v0.3.0")
	if snap.Link != LinkUnknown {
		t.Errorf("an unreadable log leaves the link unknown, got %q", snap.Link)
	}

	snap = CollectAgent(t.Context(), fakeAgentSystem("inactive", nil), agentConfig(t, t.TempDir()), "v0.3.0")
	if snap.Enrolled || snap.Problem != "" {
		t.Errorf("an agent without credentials is not enrolled, and that is no problem: %+v", snap)
	}

	snap = CollectAgent(t.Context(), fakeAgentSystem("inactive", nil), filepath.Join(t.TempDir(), "missing.yaml"), "v0.3.0")
	if snap.Problem == "" {
		t.Error("a missing configuration file is reported")
	}
}

func TestCollectAgentRoleFromRegistry(t *testing.T) {
	dir := enrolledDir(t)
	cfg := agentConfig(t, dir)

	// Before Welcome / UpdateClusterState, role is empty and rendered as not known.
	sys := fakeAgentSystem("active", connectedLog)
	sys.ReadFile = func(p string) ([]byte, error) {
		if p == RoleFile {
			return []byte("agent\n"), nil
		}
		return nil, os.ErrNotExist
	}
	snap := CollectAgent(t.Context(), sys, cfg, "v0.3.0")
	if snap.Role != "" {
		t.Errorf("unassigned role = %q, want empty", snap.Role)
	}
	if snap.InstalledAs != RoleAgent {
		t.Errorf("installed_as = %q, want %q", snap.InstalledAs, RoleAgent)
	}
	var b bytes.Buffer
	if err := WriteAgentStatus(&b, snap, FormatText, fixedNow); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "not known") || !strings.Contains(b.String(), "Installed as") {
		t.Errorf("status output missing not known or Installed as:\n%s", b.String())
	}

	// Once Welcome / UpdateClusterState writes node-state.json, role comes from it.
	if err := noderole.NewStore(dir).Save(noderole.State{Role: noderole.RoleHubRedundant, Term: 2}); err != nil {
		t.Fatal(err)
	}
	snap = CollectAgent(t.Context(), sys, cfg, "v0.3.0")
	if snap.Role != string(noderole.RoleHubRedundant) {
		t.Errorf("assigned role = %q, want %q", snap.Role, noderole.RoleHubRedundant)
	}
}

func TestAgentStatusOutput(t *testing.T) {
	cfg := agentConfig(t, enrolledDir(t))
	for _, tc := range []struct {
		name   string
		italic bool
		f      Format
	}{
		{"agent-status", false, FormatText},
		{"agent-status-it", true, FormatText},
		{"agent-status-plain", false, FormatPlain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.italic {
				italian(t)
			}
			snap := CollectAgent(t.Context(), fakeAgentSystem("active", connectedLog), cfg, "v0.3.0")
			var b bytes.Buffer
			if err := WriteAgentStatus(&b, snap, tc.f, fixedNow); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(b.String(), "inactive") {
				t.Error("a working agent is not reported as inactive")
			}
			golden(t, tc.name, stableAgentPaths(b.String()))
		})
	}
	snap := CollectAgent(t.Context(), fakeAgentSystem("active", connectedLog), cfg, "v0.3.0")
	var b bytes.Buffer
	if err := WriteAgentStatus(&b, snap, FormatJSON, fixedNow); err != nil || !strings.Contains(b.String(), `"link": "connected"`) {
		t.Errorf("json: %v %s", err, b.String())
	}
}

func TestAgentScreens(t *testing.T) {
	cfg := agentConfig(t, enrolledDir(t))
	for _, tc := range []struct {
		name  string
		it    bool
		state string
		keys  []tea.KeyMsg
	}{
		{"agent-screen", false, "active", nil},
		{"agent-screen-it", true, "active", nil},
		{"agent-screen-logs", false, "active", []tea.KeyMsg{rune1('2')}},
		{"agent-screen-restart-confirm", false, "active", []tea.KeyMsg{rune1('r')}},
		{"agent-screen-stopped", false, "inactive", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.it {
				italian(t)
			}
			m := NewAgent(AgentOptions{System: fakeAgentSystem(tc.state, connectedLog), ConfigFile: cfg, Version: "v0.3.0", Unicode: true,
				Restart: func(context.Context) error { return nil }})
			next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
			m = settleAgent(t, next.(AgentModel), next.(AgentModel).collect())
			for _, k := range tc.keys {
				next, cmd := m.Update(k)
				m = settleAgent(t, next.(AgentModel), cmd)
			}
			golden(t, tc.name, stableAgentPaths(trimLines(m.View())))
		})
	}
}

func TestAgentRestartAsksFirst(t *testing.T) {
	restarted := 0
	m := NewAgent(AgentOptions{System: fakeAgentSystem("active", connectedLog), ConfigFile: agentConfig(t, enrolledDir(t)), Version: "v0.3.0",
		Restart: func(context.Context) error { restarted++; return nil }})
	m = settleAgent(t, m, m.collect())
	for _, k := range []tea.KeyMsg{rune1('r'), rune1('n')} {
		next, cmd := m.Update(k)
		m = settleAgent(t, next.(AgentModel), cmd)
	}
	if restarted != 0 {
		t.Fatal("n must not restart the agent")
	}
	for _, k := range []tea.KeyMsg{rune1('r'), rune1('y')} {
		next, cmd := m.Update(k)
		m = settleAgent(t, next.(AgentModel), cmd)
	}
	if restarted != 1 || m.notice != T.AgentMsgRestarted {
		t.Errorf("restarted %d times, notice %q", restarted, m.notice)
	}
}

func settleAgent(t *testing.T, m AgentModel, cmd tea.Cmd) AgentModel {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = settleAgent(t, m, c)
		}
		return m
	}
	if _, quit := msg.(tea.QuitMsg); quit || msg == nil {
		return m
	}
	next, cmd := m.Update(msg)
	return settleAgent(t, next.(AgentModel), cmd)
}

func typeKeys(t *testing.T, m AgentModel, s string) AgentModel {
	t.Helper()
	for _, r := range s {
		next, _ := m.Update(rune1(r))
		m = next.(AgentModel)
	}
	return m
}

func clearInput(t *testing.T, m AgentModel, n int) AgentModel {
	t.Helper()
	for range n {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
		m = next.(AgentModel)
	}
	return m
}

func TestAgentMismatchView(t *testing.T) {
	cfg := agentConfig(t, enrolledDir(t))
	mismatchLog := []string{`level=ERROR msg="hub CA mismatch: the endpoint answered with a different CA"`}
	m := NewAgent(AgentOptions{
		System:     fakeAgentSystem("active", mismatchLog),
		ConfigFile: cfg,
		Version:    "v0.3.0",
		ChangeHub:  func(context.Context, string) error { return nil },
		ResetNode:  func(context.Context) error { return nil },
	})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	m = settleAgent(t, next.(AgentModel), next.(AgentModel).collect())
	if m.snap.Link != LinkMismatch {
		t.Fatalf("link = %q, want %q", m.snap.Link, LinkMismatch)
	}
	view := m.View()
	if !strings.Contains(view, T.AgentLinkMismatch) || !strings.Contains(view, T.HelpChangeHub) || !strings.Contains(view, T.HelpResetNode) {
		t.Errorf("mismatch view missing expected text:\n%s", view)
	}
}

func TestAgentChangeHubFlow(t *testing.T) {
	cfg := agentConfig(t, enrolledDir(t))

	// Non-root is refused immediately without entering edit mode.
	nonRoot := NewAgent(AgentOptions{
		System:     fakeAgentSystem("active", connectedLog),
		ConfigFile: cfg,
		Version:    "v0.3.0",
		IsRoot:     func() bool { return false },
		ChangeHub:  func(context.Context, string) error { t.Fatal("must not call ChangeHub without root"); return nil },
	})
	nonRoot = settleAgent(t, nonRoot, nonRoot.collect())
	next, cmd := nonRoot.Update(rune1('h'))
	nonRoot = settleAgent(t, next.(AgentModel), cmd)
	if nonRoot.hubEdit || nonRoot.notice != T.AgentNeedRoot || !nonRoot.noticeIsErr {
		t.Fatalf("non-root: hubEdit=%v notice=%q isErr=%v", nonRoot.hubEdit, nonRoot.notice, nonRoot.noticeIsErr)
	}

	// Unenrolled agent cannot change hub.
	unenrolledCfg := agentConfig(t, t.TempDir())
	unenrolled := NewAgent(AgentOptions{
		System:     fakeAgentSystem("inactive", nil),
		ConfigFile: unenrolledCfg,
		Version:    "v0.3.0",
		IsRoot:     func() bool { return true },
		ChangeHub:  func(context.Context, string) error { t.Fatal("must not call ChangeHub when not enrolled"); return nil },
	})
	unenrolled = settleAgent(t, unenrolled, unenrolled.collect())
	next, cmd = unenrolled.Update(rune1('h'))
	unenrolled = settleAgent(t, next.(AgentModel), cmd)
	if unenrolled.hubEdit || unenrolled.notice != T.AgentHubNotEnrolled {
		t.Fatalf("unenrolled: hubEdit=%v notice=%q", unenrolled.hubEdit, unenrolled.notice)
	}

	// Root + enrolled: test invalid addr, unreachable, wrong CA, then success on retry.
	var tried []string
	m := NewAgent(AgentOptions{
		System:     fakeAgentSystem("active", connectedLog),
		ConfigFile: cfg,
		Version:    "v0.3.0",
		IsRoot:     func() bool { return true },
		ChangeHub: func(_ context.Context, addr string) error {
			tried = append(tried, addr)
			switch addr {
			case "down.lan:8443":
				return errors.New("dial tcp: connection refused")
			case "wrong.lan:8443":
				return pki.ErrHubCAMismatch
			case "good.lan:8443":
				return nil
			default:
				return errors.New("unexpected")
			}
		},
	})
	m = settleAgent(t, m, m.collect())

	// Press 'h' -> opens edit pre-filled with current hub.
	next, cmd = m.Update(rune1('h'))
	m = settleAgent(t, next.(AgentModel), cmd)
	if !m.hubEdit || m.hubInput.Value() != "hub.example:8443" {
		t.Fatalf("after h: hubEdit=%v val=%q", m.hubEdit, m.hubInput.Value())
	}

	// 1. Invalid address -> rejected locally without calling ChangeHub.
	m = clearInput(t, m, len(m.hubInput.Value()))
	m = typeKeys(t, m, "bad-no-port")
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = settleAgent(t, next.(AgentModel), cmd)
	if !m.hubEdit || m.hubErr != T.AgentHubBadAddr || len(tried) != 0 {
		t.Fatalf("bad addr: hubEdit=%v hubErr=%q tried=%v", m.hubEdit, m.hubErr, tried)
	}

	// 2. Unreachable -> stays in edit mode with unreachable error.
	m = clearInput(t, m, len(m.hubInput.Value()))
	m = typeKeys(t, m, "down.lan:8443")
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = settleAgent(t, next.(AgentModel), cmd)
	if !m.hubEdit || !strings.Contains(m.hubErr, "down.lan:8443") || !strings.Contains(m.hubErr, "connection refused") {
		t.Fatalf("unreachable: hubEdit=%v hubErr=%q", m.hubEdit, m.hubErr)
	}

	// 3. Wrong CA -> stays in edit mode with CA mismatch error.
	m = clearInput(t, m, len(m.hubInput.Value()))
	m = typeKeys(t, m, "wrong.lan:8443")
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = settleAgent(t, next.(AgentModel), cmd)
	if !m.hubEdit || m.hubErr != "wrong.lan:8443 answered with a different hub CA (kept previous address). Try another address or press Esc." {
		t.Fatalf("wrong CA: hubEdit=%v hubErr=%q", m.hubEdit, m.hubErr)
	}

	// 4. Retry with good hub -> closes edit mode and reports success.
	m = clearInput(t, m, len(m.hubInput.Value()))
	m = typeKeys(t, m, "good.lan:8443")
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = settleAgent(t, next.(AgentModel), cmd)
	if m.hubEdit || m.noticeIsErr || !strings.Contains(m.notice, "good.lan:8443") {
		t.Fatalf("success: hubEdit=%v notice=%q isErr=%v", m.hubEdit, m.notice, m.noticeIsErr)
	}
	if len(tried) != 3 {
		t.Errorf("tried = %v, want 3 attempts", tried)
	}

	// Esc cancels edit cleanly.
	next, cmd = m.Update(rune1('h'))
	m = settleAgent(t, next.(AgentModel), cmd)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = settleAgent(t, next.(AgentModel), cmd)
	if m.hubEdit {
		t.Error("esc must close hub edit")
	}
}

func TestAgentStandardResetFlow(t *testing.T) {
	dir := enrolledDir(t)
	cfg := agentConfig(t, dir)

	// Non-root is refused.
	nonRoot := NewAgent(AgentOptions{
		System:     fakeAgentSystem("active", connectedLog),
		ConfigFile: cfg,
		Version:    "v0.3.0",
		IsRoot:     func() bool { return false },
		ResetNode:  func(context.Context) error { t.Fatal("must not reset without root"); return nil },
	})
	nonRoot = settleAgent(t, nonRoot, nonRoot.collect())
	next, cmd := nonRoot.Update(rune1('x'))
	nonRoot = settleAgent(t, next.(AgentModel), cmd)
	if nonRoot.resetConfirm || nonRoot.notice != T.AgentNeedRoot {
		t.Fatalf("non-root reset: confirm=%v notice=%q", nonRoot.resetConfirm, nonRoot.notice)
	}

	// Root: 'x' then 'n' cancels; 'x' then 'y' runs ResetNode.
	resets := 0
	m := NewAgent(AgentOptions{
		System:     fakeAgentSystem("active", connectedLog),
		ConfigFile: cfg,
		Version:    "v0.3.0",
		IsRoot:     func() bool { return true },
		ResetNode:  func(context.Context) error { resets++; return nil },
	})
	m = settleAgent(t, m, m.collect())
	for _, k := range []tea.KeyMsg{rune1('x'), rune1('n')} {
		next, cmd = m.Update(k)
		m = settleAgent(t, next.(AgentModel), cmd)
	}
	if resets != 0 {
		t.Fatal("n must not reset the node")
	}
	for _, k := range []tea.KeyMsg{rune1('x'), rune1('y')} {
		next, cmd = m.Update(k)
		m = settleAgent(t, next.(AgentModel), cmd)
	}
	if resets != 1 || m.notice != T.AgentResetDone || m.noticeIsErr {
		t.Fatalf("confirmed reset: resets=%d notice=%q isErr=%v", resets, m.notice, m.noticeIsErr)
	}

	// After reset (empty hub: and empty data_dir), CollectAgent reports not
	// enrolled and no configuration problem.
	emptyDir := t.TempDir()
	resetCfg := filepath.Join(t.TempDir(), "agent.yaml")
	if err := os.WriteFile(resetCfg, []byte("hub: \"\"\ndata_dir: "+emptyDir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snap := CollectAgent(t.Context(), fakeAgentSystem("inactive", nil), resetCfg, "v0.3.0")
	if snap.Enrolled || snap.Problem != "" || snap.Hub != "" || snap.Link != LinkStopped {
		t.Errorf("post-reset snapshot: %+v", snap)
	}
}

func TestAgentWorkloadsToggle(t *testing.T) {
	dir := enrolledDir(t)
	cfg := agentConfig(t, dir)

	// Non-root is refused.
	nonRoot := NewAgent(AgentOptions{
		System:       fakeAgentSystem("active", connectedLog),
		ConfigFile:   cfg,
		Version:      "v0.3.0",
		IsRoot:       func() bool { return false },
		SetWorkloads: func(context.Context, bool) error { t.Fatal("must not toggle without root"); return nil },
	})
	nonRoot = settleAgent(t, nonRoot, nonRoot.collect())
	next, cmd := nonRoot.Update(rune1('w'))
	nonRoot = settleAgent(t, next.(AgentModel), cmd)
	if nonRoot.workloadsConfirm != "" || nonRoot.notice != T.AgentNeedRoot {
		t.Fatalf("non-root workloads: confirm=%q notice=%q", nonRoot.workloadsConfirm, nonRoot.notice)
	}

	// Root: 'w' then 'y' enables workloads.
	var got []bool
	m := NewAgent(AgentOptions{
		System:     fakeAgentSystem("active", connectedLog),
		ConfigFile: cfg,
		Version:    "v0.3.0",
		IsRoot:     func() bool { return true },
		SetWorkloads: func(_ context.Context, on bool) error {
			got = append(got, on)
			return nil
		},
	})
	m = settleAgent(t, m, m.collect())
	for _, k := range []tea.KeyMsg{rune1('w'), rune1('y')} {
		next, cmd = m.Update(k)
		m = settleAgent(t, next.(AgentModel), cmd)
	}
	if len(got) != 1 || !got[0] || m.notice != T.MsgWorkloadsSavedOn || m.noticeIsErr {
		t.Fatalf("confirmed workloads toggle: got=%v notice=%q isErr=%v", got, m.notice, m.noticeIsErr)
	}
}
