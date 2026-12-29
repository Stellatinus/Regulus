package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CodexCircle/Regulus/internal/alerts"
	"github.com/CodexCircle/Regulus/internal/auth"
)

// alertAPIs gives a client for an admin, an operator and a viewer of one hub,
// with the alerts API on.
func alertAPIs(t *testing.T, h *Hub) (admin, operator, viewer *api) {
	t.Helper()
	ctx := context.Background()
	adm, session, _, err := h.auth.Setup(ctx, h.auth.SetupToken(), "admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Fleet: h, Updates: h.updates, Rollout: h, Plugins: h, Disks: h, Version: h.version, Certificates: h, Alerts: h.alertControl()})
	mk := func(name string, role auth.Role) *api {
		cookie := session
		if role != auth.RoleAdmin {
			if _, err := h.auth.CreateUser(ctx, adm, name, "correct horse battery", role); err != nil {
				t.Fatal(err)
			}
			_, cookie, _, err = h.auth.Login(ctx, "1.1.1.1", name, "correct horse battery")
			if err != nil {
				t.Fatal(err)
			}
		}
		return &api{t: t, handler: handler, cookie: &http.Cookie{Name: auth.CookieName, Value: cookie}}
	}
	return mk("admin", auth.RoleAdmin), mk("olga", auth.RoleOperator), mk("vic", auth.RoleViewer)
}

// openOneAlert makes the offline server an alert at once (the rule waits no time).
func openOneAlert(t *testing.T, h *Hub) alerts.Alert {
	t.Helper()
	ctx := context.Background()
	enrollNew(t, h, "db1")
	rules, _ := h.Alerts().Rules(ctx)
	for _, r := range rules {
		if r.Condition == alerts.AgentOffline {
			r.Duration = 0
			if err := h.Alerts().SetRule(ctx, r, "test"); err != nil {
				t.Fatal(err)
			}
		}
	}
	h.evaluateAlerts(ctx)
	list := openAlerts(t, h)[alerts.AgentOffline]
	if len(list) != 1 {
		t.Fatalf("alerts = %+v", list)
	}
	return list[0]
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return v
}

// A viewer lists the alerts, an operator acknowledges one, an admin changes a
// rule, and each of them is audited (#415).
func TestAlertsAPIByRole(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin, operator, viewer := alertAPIs(t, h)
	al := openOneAlert(t, h)

	// The viewer sees the alerts and the rules, and may do nothing else.
	rec := viewer.do("GET", "/api/alerts", nil)
	list := decode[[]alerts.Alert](t, rec)
	if rec.Code != http.StatusOK || len(list) != 1 || list[0].ID != al.ID || list[0].State != alerts.StateOpen {
		t.Fatalf("viewer list: %d %s", rec.Code, rec.Body)
	}
	if rec := viewer.do("GET", "/api/alerts/rules", nil); rec.Code != http.StatusOK || len(decode[[]ruleJSON](t, rec)) != len(alerts.Conditions()) {
		t.Errorf("viewer rules: %d %s", rec.Code, rec.Body)
	}
	if rec := viewer.do("POST", "/api/alerts/"+strconv.FormatInt(al.ID, 10)+"/acknowledge", map[string]any{}); rec.Code != http.StatusForbidden {
		t.Errorf("a viewer acknowledged: %d", rec.Code)
	}
	if rec := operator.do("PATCH", "/api/alerts/rules/disk_full", map[string]any{"threshold": 80}); rec.Code != http.StatusForbidden {
		t.Errorf("an operator changed a rule: %d", rec.Code)
	}

	// The operator acknowledges it; doing it again is a conflict.
	rec = operator.do("POST", "/api/alerts/"+strconv.FormatInt(al.ID, 10)+"/acknowledge", map[string]any{})
	got := decode[alerts.Alert](t, rec)
	if rec.Code != http.StatusOK || got.State != alerts.StateAcknowledged || got.AcknowledgedBy != "olga" || got.AcknowledgedAt == nil {
		t.Fatalf("acknowledge: %d %s", rec.Code, rec.Body)
	}
	rec = operator.do("POST", "/api/alerts/"+strconv.FormatInt(al.ID, 10)+"/acknowledge", map[string]any{})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), codeAlertNotOpen) {
		t.Errorf("again: %d %s", rec.Code, rec.Body)
	}
	if rec := operator.do("POST", "/api/alerts/99999/acknowledge", map[string]any{}); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), codeAlertNotFound) {
		t.Errorf("unknown: %d %s", rec.Code, rec.Body)
	}
	if rec := operator.do("POST", "/api/alerts/abc/acknowledge", map[string]any{}); rec.Code != http.StatusNotFound {
		t.Errorf("not a number: %d", rec.Code)
	}

	// The admin changes a rule: only the fields sent, and the engine uses it.
	rec = admin.do("PATCH", "/api/alerts/rules/disk_full", map[string]any{"threshold": 80, "critical_threshold": 95, "duration_seconds": 120, "enabled": true})
	rule := decode[ruleJSON](t, rec)
	if rec.Code != http.StatusOK || rule.Threshold != 80 || rule.CriticalThreshold != 95 || rule.DurationSeconds != 120 || rule.Severity != "warning" {
		t.Fatalf("set rule: %d %s", rec.Code, rec.Body)
	}
	rules, _ := h.Alerts().Rules(context.Background())
	for _, r := range rules {
		if r.Condition == alerts.DiskFull && (r.Threshold != 80 || r.Duration != 2*time.Minute) {
			t.Errorf("the engine has %+v", r)
		}
	}

	// A list in every state, and the audit trail.
	if rec := viewer.do("GET", "/api/alerts?state=all&limit=10", nil); rec.Code != http.StatusOK {
		t.Errorf("state=all: %d", rec.Code)
	}
	list = decode[[]alerts.Alert](t, viewer.do("GET", "/api/alerts?state=acknowledged", nil))
	if len(list) != 1 {
		t.Errorf("acknowledged = %+v", list)
	}
	events := auditEvents(t, h)
	for _, want := range []string{auth.EventAlertOpened, auth.EventAlertAcknowledged, auth.EventAlertRuleChanged} {
		if !contains(events, want) {
			t.Errorf("no %s in the audit log: %v", want, events)
		}
	}
	entries, _ := h.auth.Audit(context.Background(), 100)
	for _, e := range entries {
		if e.Event == auth.EventAlertOpened && (e.Actor != auth.SystemActor || e.Code != auth.CodeAlertOpened || e.Args["condition"] != "agent_offline") {
			t.Errorf("alert_opened = %+v", e)
		}
		if e.Event == auth.EventAlertAcknowledged && e.Actor != "olga" {
			t.Errorf("alert_acknowledged by %q", e.Actor)
		}
		if e.Event == auth.EventAlertRuleChanged && e.Actor != "admin" && e.Args["condition"] == "disk_full" {
			t.Errorf("alert_rule_changed by %q", e.Actor)
		}
	}
}

func TestAlertsAPIRefusesWhatIsNotValid(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin, _, viewer := alertAPIs(t, h)
	for name, c := range map[string]struct {
		method, path string
		body         any
		who          *api
		code         int
		errCode      string
	}{
		"unknown condition":  {"PATCH", "/api/alerts/rules/nope", map[string]any{"enabled": true}, admin, 404, codeAlertCondition},
		"threshold over 100": {"PATCH", "/api/alerts/rules/disk_full", map[string]any{"threshold": 150}, admin, 400, codeAlertRuleBad},
		"critical below":     {"PATCH", "/api/alerts/rules/disk_full", map[string]any{"threshold": 90, "critical_threshold": 80}, admin, 400, codeAlertRuleBad},
		"bad severity":       {"PATCH", "/api/alerts/rules/disk_full", map[string]any{"severity": "meh"}, admin, 400, codeAlertRuleBad},
		"negative duration":  {"PATCH", "/api/alerts/rules/disk_full", map[string]any{"duration_seconds": -5}, admin, 400, codeAlertRuleBad},
		"huge duration":      {"PATCH", "/api/alerts/rules/disk_full", map[string]any{"duration_seconds": 9223372036854775807}, admin, 400, codeAlertRuleBad},
		"unknown field":      {"PATCH", "/api/alerts/rules/disk_full", map[string]any{"bogus": 1}, admin, 400, codeInvalidJSON},
		"bad state":          {"GET", "/api/alerts?state=nope", nil, viewer, 400, codeAlertState},
		"bad limit":          {"GET", "/api/alerts?limit=0", nil, viewer, 400, "invalid_limit"},
	} {
		rec := c.who.do(c.method, c.path, c.body)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.errCode) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Nothing changed.
	rules, _ := h.Alerts().Rules(context.Background())
	for _, r := range rules {
		if r.Condition == alerts.DiskFull && (r.Threshold != 90 || r.Severity != alerts.Warning) {
			t.Errorf("a refused change was saved: %+v", r)
		}
	}
	// With no alerts the list is an empty array, not null.
	if rec := viewer.do("GET", "/api/alerts", nil); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("empty list = %q", rec.Body)
	}
}

func TestAnAlertThatResolvesIsAudited(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	alertAPIs(t, h)
	al := openOneAlert(t, h)
	// The rule is turned off: the alert resolves with that reason.
	rules, _ := h.Alerts().Rules(context.Background())
	for _, r := range rules {
		if r.Condition == alerts.AgentOffline {
			r.Enabled = false
			_ = h.Alerts().SetRule(context.Background(), r, "test")
		}
	}
	h.evaluateAlerts(context.Background())
	entries, _ := h.auth.Audit(context.Background(), 100)
	var found bool
	for _, e := range entries {
		if e.Event == auth.EventAlertResolved && e.Args["reason"] == alerts.ReasonRuleOff && e.Actor == auth.SystemActor {
			found = true
		}
	}
	if !found {
		t.Errorf("alert %d resolved without an audit event", al.ID)
	}
}
