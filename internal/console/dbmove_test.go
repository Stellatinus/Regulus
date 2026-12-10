package console

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CodexCircle/Regulus/internal/dbmigrate"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// fakeMove is a running hub as the console reaches it over the local socket.
type fakeMove struct {
	st       dbmigrate.Status
	checks   []dbmigrate.Check
	requests []dbmigrate.Request
	started  []dbmigrate.Request
	startErr error
	prepared int
	switched int
	cancels  int
}

func (f *fakeMove) Status(context.Context) (dbmigrate.Status, error) { return f.st, nil }
func (f *fakeMove) Check(_ context.Context, r dbmigrate.Request) ([]dbmigrate.Check, error) {
	f.requests = append(f.requests, r)
	return f.checks, nil
}
func (f *fakeMove) Start(_ context.Context, r dbmigrate.Request) (dbmigrate.Status, error) {
	f.started = append(f.started, r)
	if f.startErr != nil {
		return dbmigrate.Status{Checks: f.checks}, f.startErr
	}
	f.st.Phase, f.st.Maintenance = dbmigrate.PhaseRunning, true
	f.st.Progress = &dbmigrate.StatusProgress{Table: "users", Index: 1, Tables: 20, Rows: 2}
	return f.st, nil
}
func (f *fakeMove) Cancel(context.Context) (dbmigrate.Status, error) {
	f.cancels++
	f.st = dbmigrate.Status{Phase: dbmigrate.PhaseIdle, Current: f.st.Current, CurrentType: f.st.CurrentType}
	return f.st, nil
}
func (f *fakeMove) Prepare(context.Context) (dbmigrate.Status, error) {
	f.prepared++
	f.st.Phase, f.st.SwitchCommand = dbmigrate.PhaseSwitchPrepared, dbmigrate.SwitchCommand
	return f.st, nil
}

// verify makes the copy end, as the hub's next answer.
func (f *fakeMove) verify() {
	f.st.Phase, f.st.Progress = dbmigrate.PhaseVerified, nil
	f.st.Result = &dbmigrate.StatusResult{Schema: 27, Rows: 42, Seconds: 1.5, Tables: []dbmigrate.TableSum{{Name: "users", Rows: 2}, {Name: "audit_log", Rows: 40}}}
}

func moveModel(t *testing.T, f *fakeMove, sw func(context.Context) (string, error)) Model {
	t.Helper()
	m := New(Options{System: fakeSystem(), ConfigFile: "testdata/config.yaml", Version: "v0.3.0", Unicode: true,
		Hooks: Hooks{DBMove: f, DBSwitch: sw}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 50})
	m = next.(Model)
	return settle(t, m, m.Init())
}

func TestConsoleMovesSQLiteToPostgres(t *testing.T) {
	for _, lang := range []string{"en", "it"} {
		t.Run(lang, func(t *testing.T) {
			if lang == "it" {
				italian(t)
			}
			f := &fakeMove{
				st:     dbmigrate.Status{Phase: dbmigrate.PhaseIdle, Current: "SQLite /var/lib/regulus/regulus.db", CurrentType: storage.TypeSQLite},
				checks: []dbmigrate.Check{{ID: dbmigrate.CheckTarget, State: dbmigrate.StateOK, Detail: "PostgreSQL 16 answers"}},
			}
			switched := 0
			m := moveModel(t, f, func(context.Context) (string, error) { switched++; return "The hub was restarted.", nil })

			// The action is listed in the Actions tab and opens the form.
			m = sendKey(t, m, rune1('5'))
			if body := strings.Join(m.actionsBody(), "\n"); !strings.Contains(body, T.ActDBMove) {
				t.Fatalf("the Actions tab does not list the move:\n%s", body)
			}
			m = sendKey(t, m, rune1('d'))
			if !m.dbm.open || !m.dbm.loaded {
				t.Fatal("the panel did not open")
			}
			view := m.View()
			for _, want := range []string{T.DBPostgres, T.DBFields[dbHost], T.DBSafe[:20]} {
				if !strings.Contains(view, want) {
					t.Errorf("the form does not show %q:\n%s", want, view)
				}
			}

			// Type the host, move to the password, type it: it is masked.
			m = sendKey(t, m, typeText("db.lan")...)
			for range dbPassword {
				m = sendKey(t, m, key(tea.KeyDown))
			}
			m = sendKey(t, m, typeText("s3cret")...)
			if strings.Contains(m.View(), "s3cret") {
				t.Fatal("the password is on the screen")
			}

			// Enter checks; the answer is shown.
			m = sendKey(t, m, key(tea.KeyEnter))
			if len(f.requests) != 1 || f.requests[0].Target.Host != "db.lan" || f.requests[0].Target.Password != "s3cret" || f.requests[0].Target.Port != 5432 {
				t.Fatalf("check requests = %+v", f.requests)
			}
			if !strings.Contains(m.View(), "PostgreSQL 16 answers") || !strings.Contains(m.View(), T.DBCheckNames["target"]) {
				t.Errorf("the checks are not shown:\n%s", m.View())
			}

			// Enter again asks; n does nothing, y starts.
			m = sendKey(t, m, key(tea.KeyEnter))
			if m.dbm.ask != "start" || !strings.Contains(m.View(), T.DBAskStart) {
				t.Fatalf("ask = %q", m.dbm.ask)
			}
			m = sendKey(t, m, rune1('n'))
			if len(f.started) != 0 {
				t.Fatal("started without a yes")
			}
			m = sendKey(t, m, key(tea.KeyEnter), rune1('y'))
			if len(f.started) != 1 || f.started[0].Target.Password != "s3cret" {
				t.Fatalf("started = %+v", f.started)
			}
			if m.dbm.inputs[dbPassword].Value() != "" {
				t.Error("the console kept the password after handing it to the hub")
			}
			if !strings.Contains(m.View(), "users") {
				t.Errorf("no progress:\n%s", m.View())
			}

			// The next tick reads the verified copy.
			f.verify()
			next, cmd := m.Update(tickMsg{})
			m = settle(t, next.(Model), cmd)
			if !strings.Contains(m.View(), "42") {
				t.Fatalf("the result is not shown:\n%s", m.View())
			}

			// s asks, then prepares and makes the switch.
			m = sendKey(t, m, rune1('s'))
			if !strings.Contains(m.View(), T.DBAskSwitch) {
				t.Fatalf("no question:\n%s", m.View())
			}
			m = sendKey(t, m, rune1('y'))
			if f.prepared != 1 || switched != 1 || m.dbm.msgErr || !strings.HasPrefix(m.dbm.msg, T.DBMsgSwitched) {
				t.Fatalf("prepared %d, switched %d, msg %q", f.prepared, switched, m.dbm.msg)
			}

			// esc closes the panel.
			m = sendKey(t, m, key(tea.KeyEsc))
			if m.dbm.open {
				t.Error("esc did not close the panel")
			}
		})
	}
}

func TestConsoleMovesPostgresToSQLiteAndCancels(t *testing.T) {
	f := &fakeMove{st: dbmigrate.Status{Phase: dbmigrate.PhaseIdle, Current: "PostgreSQL regulus@db:5432/regulus", CurrentType: storage.TypePostgres}}
	m := moveModel(t, f, nil)
	m = sendKey(t, m, rune1('d'))
	if strings.Contains(m.View(), T.DBFields[dbHost]+" ") || !strings.Contains(m.View(), T.DBMoveAside) {
		t.Fatalf("the SQLite form is not shown:\n%s", m.View())
	}
	m = sendKey(t, m, rune1(' '), key(tea.KeyEnter), key(tea.KeyEnter), rune1('y'))
	if len(f.started) != 1 || f.started[0].Target.Type != storage.TypeSQLite || !f.started[0].MoveAside {
		t.Fatalf("started = %+v", f.started)
	}
	f.verify()
	next, cmd := m.Update(tickMsg{})
	m = settle(t, next.(Model), cmd)

	// Without the switch hook (not root) the switch is only prepared, with the command.
	m = sendKey(t, m, rune1('s'))
	if !strings.Contains(m.View(), T.DBAskPrepare) {
		t.Fatalf("no question:\n%s", m.View())
	}
	m = sendKey(t, m, rune1('y'))
	if f.prepared != 1 || !strings.Contains(m.View(), dbmigrate.SwitchCommand) {
		t.Fatalf("prepared %d:\n%s", f.prepared, m.View())
	}

	m = sendKey(t, m, rune1('c'), rune1('y'))
	if f.cancels != 1 || m.dbm.status.Phase != dbmigrate.PhaseIdle || m.dbm.msg != T.DBMsgCancelled {
		t.Fatalf("cancels %d, phase %q, msg %q", f.cancels, m.dbm.status.Phase, m.dbm.msg)
	}
}

func TestConsoleShowsWhyAMoveWasRefused(t *testing.T) {
	f := &fakeMove{
		st:       dbmigrate.Status{Phase: dbmigrate.PhaseIdle, Current: "SQLite", CurrentType: storage.TypeSQLite},
		checks:   []dbmigrate.Check{{ID: dbmigrate.CheckTargetEmpty, State: dbmigrate.StateFail, Detail: "the target already has Regulus tables"}},
		startErr: errors.New("some checks failed"),
	}
	m := moveModel(t, f, nil)
	m = sendKey(t, m, rune1('d'), key(tea.KeyEnter))
	if !m.dbm.msgErr || m.dbm.msg != T.DBMsgChecksFailed {
		t.Fatalf("msg %q", m.dbm.msg)
	}
	// A failed check never offers the start.
	m = sendKey(t, m, key(tea.KeyEnter))
	if m.dbm.ask != "" {
		t.Fatal("a start was offered with a failed check")
	}
	if !strings.Contains(m.View(), "the target already has Regulus tables") {
		t.Errorf("the failed check is not shown:\n%s", m.View())
	}
}

func TestConsoleWithoutTheHubSaysWhy(t *testing.T) {
	m := New(Options{System: fakeSystem(), ConfigFile: "testdata/config.yaml", Version: "v0.3.0", Unicode: true})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = settle(t, next.(Model), next.(Model).Init())
	m = sendKey(t, m, rune1('d'))
	if m.dbm.open || !m.noticeIsErr || !strings.Contains(m.notice, T.WhyDBMove) {
		t.Fatalf("open %v, notice %q", m.dbm.open, m.notice)
	}
}
