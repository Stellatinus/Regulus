package hub

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CodexCircle/Regulus/internal/alerts"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/hostsync"
	"github.com/CodexCircle/Regulus/packaging"
)

// behindHost is a machine with every unit of this version installed by the
// package but regulus.service, which differs, and regulus-update-confirm,
// which is nowhere.
func behindHost(t *testing.T) (Option, string) {
	t.Helper()
	pkg, etc := t.TempDir(), t.TempDir()
	entries, err := packaging.Units.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := packaging.Units.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if e.Name() == "regulus.service" {
			data = []byte("an older unit\n")
		}
		if e.Name() == "regulus-update-confirm.service" {
			continue
		}
		if err := os.WriteFile(filepath.Join(pkg, e.Name()), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return WithHostOptions(func(o *hostsync.Options) {
		o.PackageDirs, o.UnitDirs, o.WriteDir = []string{pkg}, []string{etc, pkg}, etc
		o.PluginsDir = filepath.Join(etc, "lib", "plugins")
		o.EnvFile, o.ConfigFile = filepath.Join(etc, "regulus.env"), filepath.Join(etc, "config.yaml")
		o.Run = func(context.Context, string, ...string) error { return errors.New("no systemd here") }
	}), pkg
}

func unitsHubConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.BuiltinAgent = false
	cfg.Updates.Apply = true
	useTestDatabase(t, &cfg)
	return cfg
}

func unitsAlert(t *testing.T, h *Hub) []alerts.Alert {
	t.Helper()
	return openAlerts(t, h)[alerts.UnitsBehind]
}

const wantInstall = "curl -fsSLO https://github.com/Stellatinus/Regulus/releases/download/v9.9.9/install.sh && sh install.sh --version 9.9.9"

// A hub whose units differ keeps one alert, with the same command, through a
// reload of the page and a restart of the hub (#691).
func TestTheAlertOfUnitsLeftBehindSurvivesReloadAndRestart(t *testing.T) {
	t.Parallel()
	cfg := unitsHubConfig(t)
	host, pkg := behindHost(t)
	ctx := context.Background()

	var cookie *http.Cookie
	read := func(h *Hub) alerts.Alert {
		t.Helper()
		handler := NewHandler(Deps{UI: fstest.MapFS{}, Log: quiet(), Auth: h.auth, Alerts: h.alertControl()})
		c := &api{t: t, handler: handler, cookie: cookie}
		rec := c.do("GET", "/api/alerts", nil)
		list := decode[[]alerts.Alert](t, rec)
		if rec.Code != http.StatusOK || len(list) != 1 {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		return list[0]
	}

	var first alerts.Alert
	t.Run("first start", func(t *testing.T) {
		h := startHubIn(t, cfg, host)
		_, session, _, err := h.auth.Setup(ctx, h.auth.SetupToken(), "admin", "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		cookie = &http.Cookie{Name: auth.CookieName, Value: session}
		h.evaluateAlerts(ctx)
		first = read(h)
		if first.Condition != alerts.UnitsBehind || first.Args["units"] != "regulus-update-confirm.service, regulus.service" ||
			!strings.Contains(first.Args["command"], wantInstall) {
			t.Fatalf("alert = %+v", first)
		}
		// The page is loaded again.
		h.evaluateAlerts(ctx)
		if again := read(h); again.ID != first.ID || again.Args["command"] != first.Args["command"] {
			t.Fatalf("after a reload: %+v", again)
		}
		// The log has the whole text.
		entries, err := h.auth.Audit(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, e := range entries {
			if e.Event == auth.EventAlertOpened && e.Code == auth.CodeAlertUnitsOpened {
				found = e.Args["command"] == first.Args["command"] && e.Args["units"] == first.Args["units"] &&
					strings.Contains(e.Detail, first.Args["command"]) && strings.Contains(e.Detail, "regulus-update-confirm.service")
			}
		}
		if !found {
			t.Fatalf("no full text in the audit log: %+v", entries)
		}
	})
	t.Run("after a restart of the hub", func(t *testing.T) {
		h := startHubIn(t, cfg, host)
		h.evaluateAlerts(ctx)
		if got := read(h); got.ID != first.ID || got.Args["command"] != first.Args["command"] || got.State != alerts.StateOpen {
			t.Fatalf("after a restart: %+v, want %+v", got, first)
		}
	})
	t.Run("closed by the hub when the units match", func(t *testing.T) {
		for _, name := range []string{"regulus.service", "regulus-update-confirm.service"} {
			data, _ := packaging.Units.ReadFile(name)
			if err := os.WriteFile(filepath.Join(pkg, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		h := startHubIn(t, cfg, host)
		for _, at := range []time.Time{time.Now(), time.Now().Add(5 * time.Minute)} {
			snap, err := h.alertSnapshot(ctx, at)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.Alerts().Evaluate(ctx, snap); err != nil {
				t.Fatal(err)
			}
		}
		list, _ := h.Alerts().List(ctx, nil, 10)
		if len(list) != 1 || list[0].ID != first.ID || list[0].State != alerts.StateResolved || list[0].ResolveReason != alerts.ReasonRecovered {
			t.Fatalf("alerts = %+v", list)
		}
	})
}

// Seeing and dismissing the alert needs core.update; a dismissal is that
// administrator's only, and leaves the text in the log (#690, #691).
func TestTheAlertOfUnitsLeftBehindByPermissionAndDismiss(t *testing.T) {
	t.Parallel()
	cfg := unitsHubConfig(t)
	host, _ := behindHost(t)
	ctx := context.Background()
	h := startHubIn(t, cfg, host)
	admin, operator, viewer := alertAPIs(t, h)
	boss, err := h.auth.CreateUser(ctx, auth.User{Username: "admin", Role: auth.RoleAdmin}, "ada", "correct horse battery", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	_, session, _, err := h.auth.Login(ctx, "1.1.1.1", boss.Username, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	other := &api{t: t, handler: admin.handler, cookie: &http.Cookie{Name: auth.CookieName, Value: session}}

	h.evaluateAlerts(ctx)
	id := strconv.FormatInt(unitsAlert(t, h)[0].ID, 10)

	for name, who := range map[string]*api{"operator": operator, "viewer": viewer} {
		if rec := who.do("GET", "/api/alerts?state=all", nil); strings.Contains(rec.Body.String(), "units_behind") {
			t.Errorf("%s sees the units: %s", name, rec.Body)
		}
		if rec := who.do("POST", "/api/alerts/"+id+"/dismiss", map[string]any{}); rec.Code != http.StatusNotFound {
			t.Errorf("%s dismiss: %d", name, rec.Code)
		}
	}
	if rec := operator.do("POST", "/api/alerts/"+id+"/acknowledge", map[string]any{}); rec.Code != http.StatusNotFound {
		t.Errorf("operator acknowledge: %d", rec.Code)
	}

	dismissed := func(rec *httptest.ResponseRecorder) bool {
		list := decode[[]alerts.Alert](t, rec)
		return len(list) == 1 && list[0].DismissedAt != nil
	}
	rec := admin.do("POST", "/api/alerts/"+id+"/dismiss", map[string]any{})
	if got := decode[alerts.Alert](t, rec); rec.Code != http.StatusOK || got.DismissedAt == nil || got.State != alerts.StateOpen {
		t.Fatalf("dismiss: %d %s", rec.Code, rec.Body)
	}
	if !dismissed(admin.do("GET", "/api/alerts", nil)) {
		t.Error("not dismissed for who dismissed it")
	}
	if dismissed(other.do("GET", "/api/alerts", nil)) {
		t.Error("dismissed for another administrator")
	}
	entries, err := h.auth.Audit(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]bool{}
	for _, e := range entries {
		if strings.Contains(e.Detail, wantInstall) {
			texts[e.Event] = true
		}
	}
	if !texts[auth.EventAlertOpened] || !texts[auth.EventAlertDismissed] {
		t.Errorf("the log lacks the text: %v", texts)
	}
}

// An agent's units are alerted with its commands; only units this hub knows
// are named, and a silent or offline agent keeps its alert.
func TestUnitsBehindOfAnAgent(t *testing.T) {
	t.Parallel()
	info := AgentInfo{ID: "web1", Version: "1.2.3", Units: &UnitsReport{Managed: true, Items: []UnitItem{
		{ID: "unit:regulus-agent.service", Kind: "unit", Name: "regulus-agent.service", Status: "differs", Fixable: true},
		{ID: "unit:regulus-agent-apt.path", Kind: "unit", Name: "regulus-agent-apt.path", Status: "missing"},
		{ID: "unit:regulus-agent-power.path", Kind: "unit", Name: "regulus-agent-power.path", Status: "inactive"},
		{ID: "unit:x", Kind: "unit", Name: "x.service; rm -rf /", Status: "missing"},
	}}}
	got, known := agentUnitsCheck(info, "web1")
	if !known || got.AgentID != "web1" || got.Units != "regulus-agent-apt.path, regulus-agent.service" {
		t.Fatalf("check = %+v, %v", got, known)
	}
	if !strings.Contains(got.Command, "sudo regulus host-sync\n") || !strings.Contains(got.Command, "--version 1.2.3") {
		t.Errorf("command = %q", got.Command)
	}
	if strings.Contains(got.Command, "HOST:PORT") || strings.Contains(got.Command, "--role agent") {
		t.Errorf("command must not emit re-enroll placeholders: %q", got.Command)
	}
	info.Version = "1.0.0; reboot"
	if got, _ := agentUnitsCheck(info, "web1"); strings.Contains(got.Command, "reboot") {
		t.Errorf("the agent's own words are in the command: %q", got.Command)
	}
	for name, i := range map[string]AgentInfo{
		"not reported": {ID: "web1"},
		"unmanaged":    {ID: "web1", Units: &UnitsReport{}},
		"update only":  {ID: "web1", UpdateOnly: true, Units: info.Units},
	} {
		if _, known := agentUnitsCheck(i, "web1"); known {
			t.Errorf("%s: known", name)
		}
	}
}
