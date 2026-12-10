package console

// dbmove.go: moving the hub's database to the other backend from the Actions
// tab (#124, docs/database.md "Moving to the other database"). The console
// does none of the work: it asks the running hub through its local socket
// (the same steps as Settings → Database in the dashboard) with the DBMove
// hook, and makes a prepared switch with the DBSwitch hook, which is
// `regulus db switch` (root writes /etc/regulus/regulus.env and restarts the
// hub). The password of a PostgreSQL target is typed once, masked, and sent
// to the hub; the console keeps it only while the form is open.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/CodexCircle/Regulus/internal/dbmigrate"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// DBMoveClient reaches the running hub's move of its database. Start returns
// the state; when the hub refuses a start because of its checks, the state's
// Checks says which ones, together with the error.
type DBMoveClient interface {
	Status(ctx context.Context) (dbmigrate.Status, error)
	Check(ctx context.Context, req dbmigrate.Request) ([]dbmigrate.Check, error)
	Start(ctx context.Context, req dbmigrate.Request) (dbmigrate.Status, error)
	Cancel(ctx context.Context) (dbmigrate.Status, error)
	Prepare(ctx context.Context) (dbmigrate.Status, error)
}

// The fields of a PostgreSQL target, in the order of the form and of
// T.DBFields.
const (
	dbHost = iota
	dbPort
	dbName
	dbUser
	dbPassword
	dbSSLMode
	dbSSLRootCert
	dbSchema
	dbFieldCount
)

// dbMove is the state of the panel. open is false when it is not shown.
type dbMove struct {
	open      bool
	loaded    bool
	status    dbmigrate.Status
	inputs    []textinput.Model
	focus     int
	moveAside bool
	checks    []dbmigrate.Check
	// checked is true when checks answer the form as it is now.
	checked bool
	ask     string // "start", "cancel", "switch" or ""
	busy    bool
	msg     string
	msgErr  bool
}

type (
	dbStatusMsg struct {
		st  dbmigrate.Status
		err error
	}
	dbChecksMsg struct {
		checks []dbmigrate.Check
		err    error
	}
	dbDoneMsg struct {
		kind string // "start", "cancel" or "switch"
		st   dbmigrate.Status
		out  string
		err  error
	}
)

// dbTimeout bounds one call to the hub; dbSwitchTimeout the switch, which
// checks the target table by table before writing the settings.
const (
	dbTimeout       = 60 * time.Second
	dbSwitchTimeout = 10 * time.Minute
)

func newDBInputs() []textinput.Model {
	values := [dbFieldCount]string{dbPort: "5432", dbName: "regulus", dbUser: "regulus", dbSSLMode: "prefer"}
	inputs := make([]textinput.Model, dbFieldCount)
	for i := range inputs {
		in := textinput.New()
		in.Prompt = ""
		in.Cursor.SetMode(cursor.CursorStatic)
		in.CharLimit = 200
		in.SetValue(values[i])
		if i == dbPassword {
			in.EchoMode = textinput.EchoPassword
			in.EchoCharacter = '*'
		}
		inputs[i] = in
	}
	inputs[0].Focus()
	return inputs
}

// dbTarget is the backend the hub would move to: the other one.
func (d dbMove) target() string {
	if d.status.CurrentType == storage.TypePostgres {
		return storage.TypeSQLite
	}
	return storage.TypePostgres
}

func (d dbMove) request() dbmigrate.Request {
	if d.target() == storage.TypeSQLite {
		return dbmigrate.Request{Target: dbmigrate.Target{Type: storage.TypeSQLite}, MoveAside: d.moveAside}
	}
	v := func(i int) string { return strings.TrimSpace(d.inputs[i].Value()) }
	port, _ := strconv.Atoi(v(dbPort))
	return dbmigrate.Request{Target: dbmigrate.Target{
		Type: storage.TypePostgres, Host: v(dbHost), Port: port, Name: v(dbName), User: v(dbUser),
		Password: d.inputs[dbPassword].Value(), SSLMode: v(dbSSLMode), SSLRootCert: v(dbSSLRootCert), Schema: v(dbSchema),
	}}
}

func (d dbMove) editable() bool {
	return d.status.Phase == dbmigrate.PhaseIdle || d.status.Phase == dbmigrate.PhaseFailed
}

func (d dbMove) checksPass() bool {
	if !d.checked {
		return false
	}
	for _, c := range d.checks {
		if c.State == dbmigrate.StateFail {
			return false
		}
	}
	return true
}

// openDB opens the panel and reads the hub's state.
func (m Model) openDB() (tea.Model, tea.Cmd) {
	if m.opt.Hooks.DBMove == nil {
		m.say(T.ActDBMove+": "+T.WhyDBMove+".", true)
		return m, nil
	}
	m.dbm = dbMove{open: true, inputs: newDBInputs()}
	return m, m.dbStatus()
}

func (m Model) dbStatus() tea.Cmd {
	c := m.opt.Hooks.DBMove
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
		defer cancel()
		st, err := c.Status(ctx)
		return dbStatusMsg{st, err}
	}
}

// dbUpdate takes the answers of the hub.
func (m Model) dbUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	d := &m.dbm
	switch msg := msg.(type) {
	case dbStatusMsg:
		if msg.err != nil {
			d.msg, d.msgErr = fmt.Sprintf(T.DBMsgFailed, msg.err), true
			return m, nil
		}
		d.status, d.loaded = msg.st, true
	case dbChecksMsg:
		d.busy = false
		if msg.err != nil {
			d.msg, d.msgErr = fmt.Sprintf(T.DBMsgFailed, msg.err), true
			return m, nil
		}
		d.checks, d.checked = msg.checks, true
		d.msg, d.msgErr = T.DBMsgChecksOK, false
		if !d.checksPass() {
			d.msg, d.msgErr = T.DBMsgChecksFailed, true
		}
	case dbDoneMsg:
		d.busy = false
		if msg.st.Phase != "" {
			d.status = msg.st
		}
		if len(msg.st.Checks) > 0 {
			d.checks, d.checked = msg.st.Checks, true
		}
		if msg.err != nil {
			d.msg, d.msgErr = fmt.Sprintf(T.DBMsgFailed, msg.err), true
			if msg.kind == "switch" {
				d.msg = fmt.Sprintf(T.DBMsgSwitchFailed, msg.err, dbmigrate.SwitchCommand)
			}
			return m, m.dbStatus()
		}
		switch msg.kind {
		case "start":
			d.msg, d.msgErr = T.DBMsgStarted, false
			// The password stays with the hub, not on this screen.
			d.inputs[dbPassword].SetValue("")
		case "cancel":
			d.msg, d.msgErr = T.DBMsgCancelled, false
			d.checked = false
		case "prepared":
			d.msg, d.msgErr = fmt.Sprintf(T.DBPrepared, dbmigrate.SwitchCommand), false
		case "switch":
			d.msg, d.msgErr = T.DBMsgSwitched, false
			if strings.TrimSpace(msg.out) != "" {
				d.msg += " " + strings.TrimSpace(msg.out)
			}
			return m, nil
		}
		return m, m.dbStatus()
	}
	return m, nil
}

// dbKey handles a key while the panel is open.
func (m Model) dbKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	d := &m.dbm
	k := msg.String()
	if d.ask != "" {
		what := d.ask
		d.ask = ""
		if k == "y" || k == "Y" {
			return m.dbRun(what)
		}
		return m, nil
	}
	if k == "esc" {
		d.inputs[dbPassword].SetValue("")
		m.dbm = dbMove{}
		return m, nil
	}
	if d.busy || !d.loaded {
		return m, nil
	}
	if d.editable() {
		return m.dbFormKey(msg)
	}
	switch k {
	case "c":
		d.ask = "cancel"
	case "s":
		if d.status.Phase == dbmigrate.PhaseVerified || d.status.Phase == dbmigrate.PhaseSwitchPrepared {
			d.ask = "switch"
		}
	}
	return m, nil
}

func (m Model) dbFormKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	d := &m.dbm
	postgres := d.target() == storage.TypePostgres
	switch msg.String() {
	case "enter":
		if d.checksPass() {
			d.ask = "start"
			return m, nil
		}
		return m.dbRun("check")
	case "tab", "down":
		if postgres {
			d.setFocus((d.focus + 1) % dbFieldCount)
		}
		return m, nil
	case "shift+tab", "up":
		if postgres {
			d.setFocus((d.focus + dbFieldCount - 1) % dbFieldCount)
		}
		return m, nil
	case " ":
		if !postgres {
			d.moveAside = !d.moveAside
			d.checked = false
			return m, nil
		}
	}
	if !postgres {
		return m, nil
	}
	before := d.inputs[d.focus].Value()
	var cmd tea.Cmd
	d.inputs[d.focus], cmd = d.inputs[d.focus].Update(msg)
	if d.inputs[d.focus].Value() != before {
		d.checked = false
	}
	return m, cmd
}

func (d *dbMove) setFocus(i int) {
	d.inputs[d.focus].Blur()
	d.focus = i
	d.inputs[i].Focus()
}

// dbRun sends a request to the hub, or runs the switch.
func (m Model) dbRun(what string) (tea.Model, tea.Cmd) {
	d := &m.dbm
	c, sw := m.opt.Hooks.DBMove, m.opt.Hooks.DBSwitch
	req := d.request()
	phase := d.status.Phase
	d.busy, d.msgErr = true, false
	switch what {
	case "check":
		d.msg = T.DBMsgChecking
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
			defer cancel()
			checks, err := c.Check(ctx, req)
			return dbChecksMsg{checks, err}
		}
	case "start":
		d.msg = T.DBMsgStarting
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
			defer cancel()
			st, err := c.Start(ctx, req)
			return dbDoneMsg{kind: "start", st: st, err: err}
		}
	case "cancel":
		d.msg = T.DBMsgCancelling
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
			defer cancel()
			st, err := c.Cancel(ctx)
			return dbDoneMsg{kind: "cancel", st: st, err: err}
		}
	case "switch":
		d.msg = T.DBMsgSwitching
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), dbSwitchTimeout)
			defer cancel()
			var st dbmigrate.Status
			if phase == dbmigrate.PhaseVerified {
				var err error
				if st, err = c.Prepare(ctx); err != nil {
					return dbDoneMsg{kind: "switch", st: st, err: err}
				}
			}
			if sw == nil {
				// Not root: the switch is prepared, an administrator makes it.
				return dbDoneMsg{kind: "prepared", st: st}
			}
			out, err := sw(ctx)
			return dbDoneMsg{kind: "switch", st: st, out: out, err: err}
		}
	}
	d.busy = false
	return m, nil
}

// dbBody is the panel, in place of the Actions tab.
func (m Model) dbBody() []string {
	d := m.dbm
	out := []string{" " + headStyle.Render(T.ActDBMove), ""}
	if !d.loaded {
		if d.msg != "" {
			out = append(out, " "+badStyle.Render(d.msg))
		}
		return append(out, " "+T.Loading)
	}
	target := T.DBSQLite
	if d.target() == storage.TypePostgres {
		target = T.DBPostgres
	}
	out = append(out, kv(T.DBNow, d.status.Current), kv(T.DBTo, target), " "+mutedStyle.Render(T.DBSafe), "")

	if d.editable() {
		if d.target() == storage.TypePostgres {
			for i, in := range d.inputs {
				marker := "  "
				label := fmt.Sprintf("%-*s", 22, T.DBFields[i])
				if i == d.focus {
					marker = m.sym("▸ ", "> ")
					label = selectStyle.Render(label)
				}
				out = append(out, " "+marker+label+in.View())
			}
		} else {
			box := "[ ]"
			if d.moveAside {
				box = "[x]"
			}
			out = append(out, "   "+box+" "+T.DBMoveAside)
		}
		out = append(out, "")
	}

	if len(d.checks) > 0 {
		out = append(out, " "+headStyle.Render(T.DBChecks))
		for _, c := range d.checks {
			out = append(out, "   "+m.dbMark(c.State)+" "+dbCheckName(c.ID)+": "+c.Detail)
		}
		out = append(out, "")
	}

	switch d.status.Phase {
	case dbmigrate.PhaseRunning:
		line := T.DBRunningStart
		if p := d.status.Progress; p != nil {
			line = fmt.Sprintf(T.DBRunning, p.Index, p.Tables, p.Table, p.Rows)
		}
		out = append(out, " "+warnStyle.Render(line))
	case dbmigrate.PhaseFailed:
		out = append(out, " "+badStyle.Render(fmt.Sprintf(T.DBFailed, d.status.Error)))
	case dbmigrate.PhaseVerified, dbmigrate.PhaseSwitchPrepared:
		if r := d.status.Result; r != nil {
			out = append(out, " "+goodStyle.Render(fmt.Sprintf(T.DBVerified, r.Rows, len(r.Tables), r.Seconds)))
			if r.MovedAside != "" {
				out = append(out, " "+fmt.Sprintf(T.DBMovedAside, r.MovedAside))
			}
		}
		if d.status.Phase == dbmigrate.PhaseSwitchPrepared {
			out = append(out, " "+fmt.Sprintf(T.DBPrepared, dbmigrate.SwitchCommand))
		}
	}
	return out
}

func (m Model) dbMark(state string) string {
	switch state {
	case dbmigrate.StateOK:
		return goodStyle.Render(m.sym("✓", "ok"))
	case dbmigrate.StateWarn:
		return warnStyle.Render("!")
	case dbmigrate.StateFail:
		return badStyle.Render(m.sym("✗", "x"))
	}
	return mutedStyle.Render("-")
}

func dbCheckName(id string) string {
	if s, ok := T.DBCheckNames[id]; ok {
		return s
	}
	return id
}

// dbFooter is the status and help lines while the panel is open.
func (m Model) dbFooter() (status, help string) {
	d := m.dbm
	switch d.ask {
	case "start":
		return warnStyle.Render(T.DBAskStart + " " + T.HelpConfirm), T.HelpConfirm
	case "cancel":
		return warnStyle.Render(T.DBAskCancel + " " + T.HelpConfirm), T.HelpConfirm
	case "switch":
		ask := T.DBAskSwitch
		if m.opt.Hooks.DBSwitch == nil {
			ask = T.DBAskPrepare
		}
		return warnStyle.Render(ask + " " + T.HelpConfirm), T.HelpConfirm
	}
	if d.msg != "" {
		style := goodStyle
		if d.msgErr {
			style = badStyle
		}
		status = style.Render(d.msg)
	}
	switch {
	case !d.loaded:
		help = T.DBHelpClose
	case d.editable() && d.target() == storage.TypePostgres:
		help = T.DBHelpForm
	case d.editable():
		help = T.DBHelpSQLite
	case d.status.Phase == dbmigrate.PhaseRunning:
		help = T.DBHelpRunning
	default:
		help = T.DBHelpVerified
	}
	return status, help
}
