package console

// agentview.go: the console of a server that runs only the agent (#434). The
// hub's screens (dashboard address, setup token, hub settings, the agents
// list) mean nothing there, and the hub's unit is not enabled, so the hub view
// would say "inactive" about a server that works. The role is what
// `install.sh --role agent` wrote in /etc/regulus/role; with it the commands
// `regulus`, `regulus console` and `regulus status` show this view instead.
//
// The agent has no local socket like the hub's: what the view shows is read
// from the machine (the unit, agent.yaml, the credentials in the data
// directory, the agent's log). In particular the link to the hub is read from
// the last connection line of the log, and says "not known" when the log has
// none; it is not the hub's own record.

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
)

// Where the packages and the installer put the role and the agent's files.
const (
	// AgentUnit is the systemd unit of the agent.
	AgentUnit = "regulus-agent"
	// RoleFile holds "agent" on a server installed with --role agent; it is
	// absent on a hub.
	RoleFile = "/etc/regulus/role"
	// DefaultAgentConfig is the agent's configuration file.
	DefaultAgentConfig = "/etc/regulus/agent.yaml"
)

// The role of a server.
const (
	RoleHub   = "hub"
	RoleAgent = "agent"
)

// How the agent stands with the hub, as the log says.
const (
	LinkConnected = "connected"
	LinkRetrying  = "retrying"
	LinkMismatch  = "mismatch"
	LinkRejected  = "rejected"
	LinkUnknown   = "unknown"
	LinkStopped   = "stopped"
)

// Role returns RoleAgent when the role file says so, RoleHub otherwise.
func Role(readFile func(string) ([]byte, error)) string {
	data, err := readFile(RoleFile)
	if err != nil {
		return RoleHub
	}
	if strings.TrimSpace(string(data)) == RoleAgent {
		return RoleAgent
	}
	return RoleHub
}

// AgentSnapshot is everything the agent view shows at one moment.
type AgentSnapshot struct {
	Role        string `json:"role"`
	InstalledAs string `json:"installed_as,omitempty"`
	Version     string `json:"version"`
	ConfigFile  string `json:"config_file"`
	// Problem is set when the configuration cannot be loaded.
	Problem string `json:"problem,omitempty"`
	// Service is the state of regulus-agent.service.
	Service string `json:"service"`
	// Running is true when the unit is active.
	Running bool `json:"running"`
	// Hub is the address of the hub's agent listener the agent connects to.
	Hub     string `json:"hub"`
	DataDir string `json:"data_dir"`
	// Enrolled is false until the agent has its credentials.
	Enrolled bool   `json:"enrolled"`
	AgentID  string `json:"agent_id,omitempty"`
	Hostname string `json:"hostname,omitempty"`
	// CertNotAfter is when the agent's certificate ends.
	CertNotAfter time.Time `json:"cert_not_after,omitzero"`
	// Link is connected, retrying, rejected, unknown or stopped.
	Link      string `json:"link"`
	Updates   bool   `json:"updates"`
	Workloads bool   `json:"workloads"`
}

// AgentSystem is how the agent view looks at the machine. Tests replace it.
type AgentSystem struct {
	Getenv       func(string) string
	ReadFile     func(string) ([]byte, error)
	Now          func() time.Time
	Hostname     func() (string, error)
	ServiceState func(ctx context.Context) string
	// Logs returns the last lines of the agent's log.
	Logs func(ctx context.Context, n int) ([]string, error)
}

// HostAgentSystem is the real machine.
func HostAgentSystem() AgentSystem {
	return AgentSystem{
		Getenv:       os.Getenv,
		ReadFile:     os.ReadFile,
		Now:          time.Now,
		Hostname:     os.Hostname,
		ServiceState: func(ctx context.Context) string { return unitState(ctx, AgentUnit) },
		Logs:         func(ctx context.Context, n int) ([]string, error) { return unitLogs(ctx, AgentUnit, n) },
	}
}

// CollectAgent gathers the snapshot of the agent view from the agent's
// configuration file (configFile), its credentials, the hub-assigned node
// state (#1015), and the machine.
func CollectAgent(ctx context.Context, sys AgentSystem, configFile, version string) AgentSnapshot {
	snap := AgentSnapshot{Version: version, ConfigFile: configFile, Link: LinkUnknown}
	var args []string
	if configFile != "" {
		args = []string{"--config", configFile}
	}
	cfg, err := config.LoadAgentRaw(args, sys.Getenv, io.Discard)
	if err != nil {
		snap.Problem = err.Error()
		cfg = config.DefaultAgent()
	}
	snap.Hub, snap.DataDir, snap.Updates, snap.Workloads = cfg.Hub, cfg.DataDir, cfg.Updates, cfg.Workloads
	if st, ok, err := noderole.NewStore(cfg.DataDir).Load(); err == nil && ok && st.Role != "" {
		snap.Role = string(st.Role)
	}
	if sys.ReadFile != nil {
		if data, err := sys.ReadFile(RoleFile); err == nil {
			if installed := strings.TrimSpace(string(data)); installed != "" {
				snap.InstalledAs = installed
			}
		}
	}
	if h, err := sys.Hostname(); err == nil {
		snap.Hostname = h
	}
	creds, err := agent.LoadCredentials(cfg.DataDir)
	switch {
	case err == nil:
		snap.Enrolled, snap.AgentID = true, creds.AgentID
		if cert, err := x509.ParseCertificate(creds.CertDER); err == nil {
			snap.CertNotAfter = cert.NotAfter
		}
	case errors.Is(err, agent.ErrNotEnrolled):
	default:
		if snap.Problem == "" {
			snap.Problem = err.Error()
		}
	}
	// An unenrolled node (for example after a standard reset) may have hub: ""
	// on purpose; only report a missing hub as a problem when enrolled, and
	// still report any other validation error.
	if snap.Problem == "" {
		if verr := cfg.Validate(); verr != nil && (snap.Enrolled || cfg.Hub != "") {
			snap.Problem = fmt.Sprintf("invalid configuration: %v", verr)
		}
	}

	snap.Service = sys.ServiceState(ctx)
	snap.Running = snap.Service == "active"
	if !snap.Running {
		snap.Link = LinkStopped
	} else if lines, err := sys.Logs(ctx, 200); err == nil {
		snap.Link = linkFromLog(lines)
	}
	return snap
}

// linkFromLog reads how the agent stands with the hub from the last line of
// its log that says so. These are the messages of internal/agent and of
// cmd/regulus/agent.go; a message that changes there must change here.
func linkFromLog(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		switch {
		case strings.Contains(l, "the hub does not accept this agent"):
			return LinkRejected
		case strings.Contains(l, "hub CA mismatch"),
			strings.Contains(l, pki.ErrHubCAMismatch.Error()),
			strings.Contains(l, pki.ErrNotHubCert.Error()):
			return LinkMismatch
		case strings.Contains(l, "connected to the hub"):
			return LinkConnected
		case strings.Contains(l, "connection to the hub lost"),
			strings.Contains(l, "another connection with this agent's identity"):
			return LinkRetrying
		}
	}
	return LinkUnknown
}

func linkWord(link string) string {
	switch link {
	case LinkConnected:
		return T.AgentLinkConnected
	case LinkRetrying:
		return T.AgentLinkRetrying
	case LinkMismatch:
		return T.AgentLinkMismatch
	case LinkRejected:
		return T.AgentLinkRejected
	case LinkStopped:
		return T.AgentLinkStopped
	}
	return T.AgentLinkUnknown
}

// agentHint is the line that tells what to do next, or "".
func agentHint(snap AgentSnapshot) string {
	switch {
	case !snap.Enrolled:
		return T.AgentHintNotEnrolled
	case snap.Link == LinkMismatch:
		return T.AgentHintMismatch
	case snap.Link == LinkRejected:
		return T.AgentHintRejected
	}
	return ""
}

func agentCert(snap AgentSnapshot, now time.Time) string {
	if snap.CertNotAfter.IsZero() {
		return "-"
	}
	days := int(snap.CertNotAfter.Sub(now).Hours() / 24)
	date := snap.CertNotAfter.UTC().Format(time.DateOnly)
	// The row is already named Certificate: drop the name the template adds.
	if snap.CertNotAfter.Before(now) {
		return strings.TrimPrefix(fmt.Sprintf(T.CertEnded, T.AgentCert, date), T.AgentCert+": ")
	}
	return strings.TrimPrefix(fmt.Sprintf(T.CertEnds, T.AgentCert, date, fmt.Sprint(days)), T.AgentCert+": ")
}

func roleWord(role string) string {
	if role == "" {
		return T.AgentRoleUnknown
	}
	return role
}

// agentRows are the rows of the status, in the console language.
func agentRows(snap AgentSnapshot, now time.Time) [][2]string {
	id := snap.AgentID
	if !snap.Enrolled {
		id = T.AgentNotEnrolled
	}
	rows := [][2]string{
		{T.AgentRole, roleWord(snap.Role)},
	}
	if snap.InstalledAs != "" {
		rows = append(rows, [2]string{T.AgentInstalledAs, snap.InstalledAs})
	}
	rows = append(rows,
		[2]string{capFirst(T.Service), AgentUnit + ": " + stateWord(snap.Service)},
		[2]string{T.Version, snap.Version},
		[2]string{T.Hub, orDash(snap.Hub, "-")},
		[2]string{T.AgentLink, linkWord(snap.Link)},
		[2]string{T.AgentID, id},
		[2]string{T.AgentHost, orDash(snap.Hostname, "-")},
		[2]string{T.AgentCert, agentCert(snap, now)},
		[2]string{T.DataDir, snap.DataDir},
		[2]string{T.WorkloadsLabel, onOff(snap.Workloads)},
		[2]string{T.ConfigFile, orDash(snap.ConfigFile, T.None)},
	)
	if snap.Problem != "" {
		rows = append(rows, [2]string{T.Problem, snap.Problem})
	}
	return rows
}

// WriteAgentStatus prints the agent view as text, --plain or --json.
func WriteAgentStatus(w io.Writer, snap AgentSnapshot, f Format, now time.Time) error {
	switch f {
	case FormatJSON:
		return writeJSON(w, snap)
	case FormatPlain:
		p := func(k string, v any) { _, _ = fmt.Fprintf(w, "%s=%v\n", k, v) }
		p("role", snap.Role)
		if snap.InstalledAs != "" {
			p("installed_as", snap.InstalledAs)
		}
		p("version", snap.Version)
		p("service", snap.Service)
		p("running", snap.Running)
		p("hub", snap.Hub)
		p("link", snap.Link)
		p("enrolled", snap.Enrolled)
		p("agent_id", snap.AgentID)
		p("hostname", snap.Hostname)
		if !snap.CertNotAfter.IsZero() {
			p("cert_not_after", snap.CertNotAfter.UTC().Format(time.RFC3339))
		}
		p("data_dir", snap.DataDir)
		p("workloads", snap.Workloads)
		p("config_file", snap.ConfigFile)
		if snap.Problem != "" {
			p("problem", snap.Problem)
		}
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, r := range agentRows(snap, now) {
		_, _ = fmt.Fprintf(tw, "%s\t%s\n", r[0], r[1])
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if h := agentHint(snap); h != "" {
		_, _ = fmt.Fprintf(w, "\n%s\n", h)
	}
	return nil
}

// unitState is `systemctl is-active` of a unit, or "unknown".
func unitState(ctx context.Context, unit string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "systemctl", "is-active", unit).Output()
	if state := strings.TrimSpace(string(out)); state != "" {
		return state
	}
	return "unknown"
}

// unitLogs returns the last n lines of the journal of a unit.
func unitLogs(ctx context.Context, unit string, n int) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "journalctl", "-u", unit, "-n", fmt.Sprint(n), "--no-pager", "-o", "cat").CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	text := strings.TrimRight(string(out), "\n")
	if text == "" {
		return nil, nil
	}
	return strings.Split(text, "\n"), nil
}

// ---------------------------------------------------------------- the screen

// AgentOptions are what the agent console needs from outside.
type AgentOptions struct {
	System     AgentSystem
	ConfigFile string
	Version    string
	Unicode    bool
	// Refresh is how often the snapshot is read again; 0 never.
	Refresh time.Duration
	// Restart restarts the agent's unit; nil means the action is not offered.
	Restart func(ctx context.Context) error
	// SSHState and SSHSwitch read and change SSH access for the dashboard's
	// terminal on this server (see Hooks); both nil hides it.
	SSHState  func(ctx context.Context) SSHState
	SSHSwitch func(ctx context.Context, on bool) (string, error)
	// IsRoot reports whether the console runs with root privileges, needed to
	// write agent.yaml, restart/stop the service and reset the node (#974).
	// Nil treats actions as permitted (used in unit tests).
	IsRoot func() bool
	// ChangeHub tests newAddr against the pinned CA, writes hub: to agent.yaml
	// and restarts the agent service. Nil hides the action.
	ChangeHub func(ctx context.Context, newAddr string) error
	// ResetNode stops regulus-agent.service, deletes credentials and enrollment
	// state in data_dir, and clears hub: in agent.yaml. Nil hides the action.
	ResetNode func(ctx context.Context) error
	// SetWorkloads toggles local workloads opt-in (SEC-2) in agent.yaml. Nil hides the action.
	SetWorkloads func(ctx context.Context, on bool) error
}

// RunAgent opens the full-screen agent console.
func RunAgent(opt AgentOptions) error {
	_, err := tea.NewProgram(NewAgent(opt), tea.WithAltScreen()).Run()
	return err
}

// AgentModel is the agent console: a Status section and a Logs section.
type AgentModel struct {
	opt              AgentOptions
	snap             AgentSnapshot
	logs             []string
	logErr           string
	loaded           bool
	logsTab          bool
	confirm          bool
	resetConfirm     bool
	workloadsConfirm string // "workloads-on", "workloads-off" or ""
	sshConfirm       string // "ssh-on", "ssh-off" or ""
	hubEdit          bool
	hubTesting       bool
	hubInput         textinput.Model
	hubErr           string
	ssh              SSHState
	sshLoaded        bool
	notice           string
	noticeIsErr      bool
	width, height    int
}

// NewAgent returns the agent console model.
func NewAgent(opt AgentOptions) AgentModel {
	in := textinput.New()
	in.Prompt = "> "
	in.Placeholder = "hub.example:8443"
	in.CharLimit = 255
	return AgentModel{opt: opt, hubInput: in}
}

type (
	agentSnapMsg struct {
		snap AgentSnapshot
		logs []string
		err  error
	}
	agentTickMsg    time.Time
	agentRestartM   struct{ err error }
	agentChangeHubM struct {
		addr string
		err  error
	}
	agentResetM     struct{ err error }
	agentWorkloadsM struct {
		on  bool
		err error
	}
)

// Init loads the first snapshot.
func (m AgentModel) Init() tea.Cmd {
	return tea.Batch(m.collect(), loadSSHState(m.opt.SSHState), m.tick())
}

func (m AgentModel) sshOffered() bool { return m.opt.SSHState != nil && m.opt.SSHSwitch != nil }

func (m AgentModel) isRoot() bool {
	if m.opt.IsRoot == nil {
		return true
	}
	return m.opt.IsRoot()
}

func (m AgentModel) tick() tea.Cmd {
	if m.opt.Refresh <= 0 {
		return nil
	}
	return tea.Tick(m.opt.Refresh, func(t time.Time) tea.Msg { return agentTickMsg(t) })
}

func (m AgentModel) collect() tea.Cmd {
	opt := m.opt
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		snap := CollectAgent(ctx, opt.System, opt.ConfigFile, opt.Version)
		logs, err := opt.System.Logs(ctx, 200)
		return agentSnapMsg{snap, logs, err}
	}
}

// Update handles keys, the refresh and the results of the work.
func (m AgentModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case agentTickMsg:
		return m, tea.Batch(m.collect(), loadSSHState(m.opt.SSHState), m.tick())
	case sshStateMsg:
		m.ssh, m.sshLoaded = SSHState(msg), true
	case sshDoneMsg:
		m.notice, m.noticeIsErr = sshResult(msg)
		return m, loadSSHState(m.opt.SSHState)
	case agentSnapMsg:
		m.snap, m.logs, m.loaded = msg.snap, msg.logs, true
		m.logErr = ""
		if msg.err != nil {
			m.logErr = msg.err.Error()
		}
	case agentRestartM:
		if msg.err != nil {
			m.notice, m.noticeIsErr = fmt.Sprintf(T.AgentMsgFailed, msg.err), true
		} else {
			m.notice, m.noticeIsErr = T.AgentMsgRestarted, false
		}
		return m, m.collect()
	case agentChangeHubM:
		m.hubTesting = false
		if msg.err != nil {
			// Keep the edit prompt open so the operator can retry as many
			// times as needed; the previous address in agent.yaml was untouched.
			if pki.IsHubMismatch(msg.err) {
				m.hubErr = fmt.Sprintf(T.AgentHubErrMismatch, msg.addr)
			} else {
				m.hubErr = fmt.Sprintf(T.AgentHubErrUnreach, msg.addr, msg.err.Error())
			}
			return m, nil
		}
		m.hubEdit = false
		m.hubErr = ""
		m.hubInput.Blur()
		m.notice, m.noticeIsErr = fmt.Sprintf(T.AgentHubSaved, msg.addr), false
		return m, m.collect()
	case agentResetM:
		if msg.err != nil {
			m.notice, m.noticeIsErr = fmt.Sprintf(T.AgentResetFailed, msg.err), true
		} else {
			m.notice, m.noticeIsErr = T.AgentResetDone, false
		}
		return m, m.collect()
	case agentWorkloadsM:
		if msg.err != nil {
			m.notice, m.noticeIsErr = fmt.Sprintf(T.MsgWorkloadsFailed, msg.err), true
		} else if msg.on {
			m.notice, m.noticeIsErr = T.MsgWorkloadsSavedOn, false
		} else {
			m.notice, m.noticeIsErr = T.MsgWorkloadsSavedOff, false
		}
		return m, m.collect()
	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m AgentModel) key(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.hubEdit {
		return m.keyHubEdit(k)
	}
	if m.resetConfirm {
		m.resetConfirm = false
		if k.String() == "y" && m.opt.ResetNode != nil {
			m.notice, m.noticeIsErr = T.AgentResetWorking, false
			reset := m.opt.ResetNode
			return m, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				return agentResetM{reset(ctx)}
			}
		}
		return m, nil
	}
	if m.workloadsConfirm != "" {
		on := m.workloadsConfirm == "workloads-on"
		m.workloadsConfirm = ""
		if k.String() == "y" && m.opt.SetWorkloads != nil {
			set := m.opt.SetWorkloads
			return m, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				return agentWorkloadsM{on: on, err: set(ctx, on)}
			}
		}
		return m, nil
	}
	if m.sshConfirm != "" {
		what := m.sshConfirm
		m.sshConfirm = ""
		if k.String() == "y" && m.sshOffered() {
			m.notice, m.noticeIsErr = T.MsgSSHWorking, false
			return m, switchSSH(m.opt.SSHSwitch, what == "ssh-on")
		}
		return m, nil
	}
	if m.confirm {
		m.confirm = false
		if k.String() == "y" && m.opt.Restart != nil {
			m.notice, m.noticeIsErr = T.AgentMsgRestarting, false
			restart := m.opt.Restart
			return m, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				return agentRestartM{restart(ctx)}
			}
		}
		return m, nil
	}
	switch k.String() {
	case "q", "ctrl+c", "esc":
		return m, tea.Quit
	case "tab", "right", "left", "1", "2":
		switch k.String() {
		case "1":
			m.logsTab = false
		case "2":
			m.logsTab = true
		default:
			m.logsTab = !m.logsTab
		}
	case "r":
		if m.opt.Restart != nil {
			m.confirm = true
		}
	case "h":
		if m.opt.ChangeHub == nil {
			return m, nil
		}
		if !m.isRoot() {
			m.notice, m.noticeIsErr = T.AgentNeedRoot, true
			return m, nil
		}
		if !m.snap.Enrolled {
			m.notice, m.noticeIsErr = T.AgentHubNotEnrolled, true
			return m, nil
		}
		m.logsTab = false
		m.hubEdit = true
		m.hubTesting = false
		m.hubErr = ""
		m.notice = ""
		m.hubInput.SetValue(m.snap.Hub)
		m.hubInput.CursorEnd()
		m.hubInput.Focus()
	case "x":
		if m.opt.ResetNode == nil {
			return m, nil
		}
		if !m.isRoot() {
			m.notice, m.noticeIsErr = T.AgentNeedRoot, true
			return m, nil
		}
		m.resetConfirm = true
	case "w":
		if m.opt.SetWorkloads == nil {
			return m, nil
		}
		if !m.isRoot() {
			m.notice, m.noticeIsErr = T.AgentNeedRoot, true
			return m, nil
		}
		if m.snap.Workloads {
			m.workloadsConfirm = "workloads-off"
		} else {
			m.workloadsConfirm = "workloads-on"
		}
	case "s":
		switch {
		case !m.sshOffered():
		case !m.sshLoaded:
			m.notice, m.noticeIsErr = T.SSHLabel+": "+T.Loading+".", true
		case m.ssh.Enabled:
			m.sshConfirm = "ssh-off"
		default:
			m.sshConfirm = "ssh-on"
		}
	}
	return m, nil
}

func (m AgentModel) keyHubEdit(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.hubTesting {
		if k.String() == "ctrl+c" {
			return m, tea.Quit
		}
		return m, nil
	}
	switch k.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.hubEdit = false
		m.hubErr = ""
		m.hubInput.Blur()
		return m, nil
	case "enter":
		addr := strings.TrimSpace(m.hubInput.Value())
		if err := config.ValidateAgentHub(addr); err != nil {
			m.hubErr = T.AgentHubBadAddr
			return m, nil
		}
		m.hubTesting = true
		m.hubErr = ""
		changeHub := m.opt.ChangeHub
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			return agentChangeHubM{addr: addr, err: changeHub(ctx, addr)}
		}
	}
	var cmd tea.Cmd
	m.hubInput, cmd = m.hubInput.Update(k)
	m.hubErr = ""
	return m, cmd
}

func (m AgentModel) sym(unicode, ascii string) string {
	if m.opt.Unicode {
		return unicode
	}
	return ascii
}

// View draws the header, the tabs, the section and the help.
func (m AgentModel) View() string {
	w, h := m.width, m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	head := titleStyle.Render(T.AgentTitle)
	if m.snap.Version != "" {
		head += " " + mutedStyle.Render(m.snap.Version)
	}
	if m.loaded {
		dot, style := m.sym("●", "*"), badStyle
		switch {
		case m.snap.Link == LinkConnected:
			style = goodStyle
		case m.snap.Link == LinkMismatch || m.snap.Link == LinkRejected:
			style = badStyle
		case m.snap.Running:
			style = warnStyle
		}
		head += "  " + style.Render(dot+" "+linkWord(m.snap.Link))
	}
	tab := func(n int, name string, on bool) string {
		label := " " + fmt.Sprintf(T.TabLabel, n, name) + " "
		if on {
			return tabOn.Render(label)
		}
		return mutedStyle.Render(label)
	}
	lines := []string{head, "", tab(1, T.TabStatus, !m.logsTab) + " " + tab(2, T.TabLogs, m.logsTab),
		mutedStyle.Render(strings.Repeat(m.sym("─", "-"), w))}

	var body []string
	switch {
	case !m.loaded:
		body = []string{" " + T.Loading}
	case m.logsTab:
		body = m.logsBody(max(h-len(lines)-3, 3))
	default:
		body = m.statusBody()
	}
	bodyH := max(h-len(lines)-3, 3)
	for len(body) < bodyH {
		body = append(body, "")
	}
	lines = append(lines, body[:min(len(body), bodyH)]...)

	status := ""
	switch {
	case m.hubTesting:
		status = warnStyle.Render(T.AgentHubChecking)
	case m.hubEdit && m.hubErr != "":
		status = badStyle.Render(m.hubErr)
	case m.resetConfirm:
		status = badStyle.Render(T.AgentResetAsk + " " + T.HelpConfirm)
	case m.workloadsConfirm == "workloads-on":
		status = warnStyle.Render(T.WorkloadsAskOn + " " + T.HelpConfirm)
	case m.workloadsConfirm == "workloads-off":
		status = warnStyle.Render(T.WorkloadsAskOff + " " + T.HelpConfirm)
	case m.confirm:
		status = warnStyle.Render(T.AgentRestartAsk + " " + T.HelpConfirm)
	case m.sshConfirm == "ssh-on":
		status = warnStyle.Render(T.SSHAsk + " " + T.HelpConfirm)
	case m.sshConfirm == "ssh-off":
		status = warnStyle.Render(T.SSHOffAsk + " " + T.HelpConfirm)
	case m.notice != "":
		style := goodStyle
		if m.noticeIsErr {
			style = badStyle
		}
		status = style.Render(m.notice)
	}
	help := T.AgentHelp
	if m.opt.Restart == nil {
		help = T.HelpQuit
	}
	if m.opt.ChangeHub != nil {
		help += "  " + T.HelpChangeHub
	}
	if m.opt.ResetNode != nil {
		help += "  " + T.HelpResetNode
	}
	if m.opt.SetWorkloads != nil {
		help += "  " + T.HelpWorkloads
	}
	if m.sshOffered() {
		help += "  " + T.HelpSSH
	}
	switch {
	case m.hubEdit:
		help = T.HelpHubEdit
	case m.confirm || m.resetConfirm || m.workloadsConfirm != "" || m.sshConfirm != "":
		help = T.HelpConfirm
	}
	if !m.opt.Unicode {
		help = strings.NewReplacer("↑/↓", "up/down", "←/→", "left/right").Replace(help)
	}
	lines = append(lines, "", " "+status, " "+mutedStyle.Render(help))
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "…")
	}
	return strings.Join(lines, "\n")
}

func (m AgentModel) statusBody() []string {
	var out []string
	rows := agentRows(m.snap, m.opt.System.Now())
	width := 0
	for _, r := range rows {
		width = max(width, len([]rune(r[0])))
	}
	for _, r := range rows {
		out = append(out, fmt.Sprintf(" %-*s  %s", width, r[0], r[1]))
	}
	if h := agentHint(m.snap); h != "" {
		style := warnStyle
		if m.snap.Link == LinkMismatch {
			style = badStyle
		}
		out = append(out, "", " "+style.Render(h))
	}
	if m.hubEdit {
		out = append(out, "", " "+headStyle.Render(T.AgentHubPrompt), " "+m.hubInput.View())
	}
	if m.sshOffered() && m.sshLoaded {
		out = append(out, "", " "+headStyle.Render(T.SSHLabel), " "+sshNow(m.ssh))
		title, info := sshAction(m.ssh)
		out = append(out, " "+mutedStyle.Render("s  "+title+": "+info))
	}
	out = append(out, "", " "+mutedStyle.Render(T.AgentHintLog))
	return out
}

func (m AgentModel) logsBody(height int) []string {
	if m.logErr != "" {
		return []string{" " + warnStyle.Render(T.LogsUnavailable+": "+m.logErr)}
	}
	if len(m.logs) == 0 {
		return []string{" " + mutedStyle.Render(T.LogsEmpty)}
	}
	lines := m.logs
	if len(lines) > height {
		lines = lines[len(lines)-height:] // the newest lines
	}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		style := lipgloss.NewStyle()
		switch logSeverity(l) {
		case 2:
			style = warnStyle
		case 3:
			style = badStyle
		}
		out = append(out, " "+style.Render(l))
	}
	return out
}

// capFirst upper-cases the first letter of a label.
func capFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}
