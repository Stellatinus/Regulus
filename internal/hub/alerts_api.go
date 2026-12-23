package hub

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/alerts"
	"github.com/CodexCircle/Regulus/internal/auth"
)

// The HTTP API of the alerts (#415, docs/alerts.md): the list, acknowledging
// one, and the rules. Delivery (email, webhooks) and the channels are #414 and
// a later step.

// AlertControl is what the API needs from the engine; *alerts.Engine is it.
type AlertControl interface {
	List(ctx context.Context, states []alerts.State, limit int) ([]alerts.Alert, error)
	Get(ctx context.Context, id int64) (alerts.Alert, error)
	Acknowledge(ctx context.Context, id int64, by string) (alerts.Alert, error)
	Dismiss(ctx context.Context, id int64, by string) (alerts.Alert, error)
	Dismissals(ctx context.Context, by string) (map[int64]time.Time, error)
	Rules(ctx context.Context) ([]alerts.Rule, error)
	SetRule(ctx context.Context, r alerts.Rule, by string) error
}

const (
	codeAlertNotFound   = "alert_not_found"
	codeAlertNotOpen    = "alert_not_open"
	codeAlertRuleBad    = "alert_rule_invalid"
	codeAlertCondition  = "alert_condition_unknown"
	codeAlertsUnavailab = "alerts_unavailable"
	codeAlertState      = "alert_state_invalid"
)

type alertHandlers struct {
	alerts AlertControl
	auth   *auth.Service
}

// ruleJSON is a rule as the API shows and takes it. Durations are seconds.
type ruleJSON struct {
	Condition         string  `json:"condition"`
	Enabled           bool    `json:"enabled"`
	Threshold         float64 `json:"threshold"`
	CriticalThreshold float64 `json:"critical_threshold"`
	DurationSeconds   int64   `json:"duration_seconds"`
	// RecoverySeconds is 0 when the rule uses its duration (at least a minute).
	RecoverySeconds int64 `json:"recovery_seconds"`
	// ReminderSeconds is 0 when there is no reminder.
	ReminderSeconds int64  `json:"reminder_seconds"`
	Severity        string `json:"severity"`
	// EffectiveRecoverySeconds is the recovery time the engine uses.
	EffectiveRecoverySeconds int64 `json:"effective_recovery_seconds"`
}

func toRuleJSON(r alerts.Rule) ruleJSON {
	return ruleJSON{
		Condition: string(r.Condition), Enabled: r.Enabled, Threshold: r.Threshold, CriticalThreshold: r.CriticalThreshold,
		DurationSeconds: int64(r.Duration / time.Second), RecoverySeconds: int64(r.Recovery / time.Second),
		ReminderSeconds: int64(r.Reminder / time.Second), Severity: string(r.Severity),
		EffectiveRecoverySeconds: int64(r.EffectiveRecovery() / time.Second),
	}
}

func (a alertHandlers) available(w http.ResponseWriter) bool {
	if a.alerts == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "alerts are not available", codeAlertsUnavailab)
		return false
	}
	return true
}

// list is GET /api/alerts?state=&limit=. state is open, acknowledged,
// resolved, a comma-separated list of them, or all; the default is open and
// acknowledged (what is still to look at). Newest first.
func (a alertHandlers) list(w http.ResponseWriter, r *http.Request) {
	if !a.available(w) {
		return
	}
	states := []alerts.State{alerts.StateOpen, alerts.StateAcknowledged}
	if v := r.URL.Query().Get("state"); v != "" {
		states = states[:0]
		for _, name := range strings.Split(v, ",") {
			switch s := alerts.State(strings.TrimSpace(name)); {
			case name == "all":
				states = []alerts.State{alerts.StateOpen, alerts.StateAcknowledged, alerts.StateResolved}
			case s == alerts.StateOpen, s == alerts.StateAcknowledged, s == alerts.StateResolved:
				if !slices.Contains(states, s) {
					states = append(states, s)
				}
			default:
				writeJSONErrorCode(w, http.StatusBadRequest, "state must be open, acknowledged, resolved or all", codeAlertState)
				return
			}
		}
	}
	limit := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeJSONErrorCode(w, http.StatusBadRequest, "limit must be a positive number", "invalid_limit")
			return
		}
		limit = n
	}
	list, err := a.alerts.List(r.Context(), states, limit)
	if err != nil {
		writeInternal(w)
		return
	}
	user, _ := auth.UserFrom(r.Context())
	dismissed, err := a.alerts.Dismissals(r.Context(), user.Username)
	if err != nil {
		writeInternal(w)
		return
	}
	list = slices.DeleteFunc(list, func(al alerts.Alert) bool { return !a.maySee(user, al.Condition) })
	for i := range list {
		if t, ok := dismissed[list[i].ID]; ok {
			list[i].DismissedAt = &t
		}
	}
	if list == nil {
		list = []alerts.Alert{}
	}
	writeJSONBody(w, http.StatusOK, list)
}

// maySee says whether the user may know of an alert of this condition. The
// units an update left behind are for who can update (core.update, #690).
func (a alertHandlers) maySee(user auth.User, c alerts.Condition) bool {
	return a.auth == nil || c != alerts.UnitsBehind || user.Can(auth.PermCoreUpdate)
}

// visible reads the id of the path and answers 404 for an alert that does not
// exist or that the user may not see.
func (a alertHandlers) visible(w http.ResponseWriter, r *http.Request) (alerts.Alert, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var al alerts.Alert
	if err == nil {
		al, err = a.alerts.Get(r.Context(), id)
		if err != nil && !errors.Is(err, alerts.ErrNotFound) {
			writeInternal(w)
			return alerts.Alert{}, false
		}
	}
	user, _ := auth.UserFrom(r.Context())
	if err != nil || !a.maySee(user, al.Condition) {
		writeJSONErrorCode(w, http.StatusNotFound, "alert not found", codeAlertNotFound)
		return alerts.Alert{}, false
	}
	return al, true
}

// dismiss is POST /api/alerts/{id}/dismiss: it hides the alert for the user
// who asks and for nobody else (#690). The log keeps its text.
func (a alertHandlers) dismiss(w http.ResponseWriter, r *http.Request) {
	if !a.available(w) {
		return
	}
	al, ok := a.visible(w, r)
	if !ok {
		return
	}
	user, _ := auth.UserFrom(r.Context())
	al, err := a.alerts.Dismiss(r.Context(), al.ID, user.Username)
	switch {
	case errors.Is(err, alerts.ErrNotOpen):
		writeJSONErrorCode(w, http.StatusConflict, "the alert is not open: it was acknowledged already or has resolved", codeAlertNotOpen)
	case err != nil:
		writeInternal(w)
	default:
		if al.Condition == alerts.UnitsBehind && a.auth != nil {
			a.auth.RecordText(r.Context(), user.Username, auth.EventAlertDismissed, al.SubjectName,
				"dismissed: "+unitsText(al), auth.CodeAlertUnitsDismissed,
				"server", al.SubjectName, "units", al.Args["units"], "command", al.Args["command"])
		} else {
			a.record(r, user.Username, auth.EventAlertDismissed, al.SubjectName, string(al.Condition)+" on "+al.SubjectName, auth.CodeAlertDismissed,
				"condition", string(al.Condition), "server", al.SubjectName)
		}
		writeJSONBody(w, http.StatusOK, al)
	}
}

// unitsText is the whole text of a units_behind alert, for the log.
func unitsText(al alerts.Alert) string {
	return "units left behind on " + al.SubjectName + ": " + al.Args["units"] + "\nrun on that machine:\n" + al.Args["command"]
}

// acknowledge is POST /api/alerts/{id}/acknowledge.
func (a alertHandlers) acknowledge(w http.ResponseWriter, r *http.Request) {
	if !a.available(w) {
		return
	}
	seen, ok := a.visible(w, r)
	if !ok {
		return
	}
	user, _ := auth.UserFrom(r.Context())
	al, err := a.alerts.Acknowledge(r.Context(), seen.ID, user.Username)
	switch {
	case errors.Is(err, alerts.ErrNotFound):
		writeJSONErrorCode(w, http.StatusNotFound, "alert not found", codeAlertNotFound)
	case errors.Is(err, alerts.ErrNotOpen):
		writeJSONErrorCode(w, http.StatusConflict, "the alert is not open: it was acknowledged already or has resolved", codeAlertNotOpen)
	case err != nil:
		writeInternal(w)
	default:
		a.record(r, user.Username, auth.EventAlertAcknowledged, al.SubjectName, string(al.Condition)+" on "+al.SubjectName, auth.CodeAlertAcknowledged,
			"condition", string(al.Condition), "server", al.SubjectName)
		writeJSONBody(w, http.StatusOK, al)
	}
}

// rules is GET /api/alerts/rules.
func (a alertHandlers) rules(w http.ResponseWriter, r *http.Request) {
	if !a.available(w) {
		return
	}
	rules, err := a.alerts.Rules(r.Context())
	if err != nil {
		writeInternal(w)
		return
	}
	out := make([]ruleJSON, 0, len(rules))
	for _, rule := range rules {
		out = append(out, toRuleJSON(rule))
	}
	writeJSONBody(w, http.StatusOK, out)
}

// setRule is PATCH /api/alerts/rules/{condition}: the fields sent change, the
// others stay. The change applies at the next evaluation.
func (a alertHandlers) setRule(w http.ResponseWriter, r *http.Request) {
	if !a.available(w) {
		return
	}
	var req struct {
		Enabled           *bool    `json:"enabled"`
		Threshold         *float64 `json:"threshold"`
		CriticalThreshold *float64 `json:"critical_threshold"`
		DurationSeconds   *int64   `json:"duration_seconds"`
		RecoverySeconds   *int64   `json:"recovery_seconds"`
		ReminderSeconds   *int64   `json:"reminder_seconds"`
		Severity          *string  `json:"severity"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	cond := alerts.Condition(r.PathValue("condition"))
	rules, err := a.alerts.Rules(r.Context())
	if err != nil {
		writeInternal(w)
		return
	}
	i := slices.IndexFunc(rules, func(x alerts.Rule) bool { return x.Condition == cond })
	if i < 0 {
		writeJSONErrorCode(w, http.StatusNotFound, "unknown condition", codeAlertCondition)
		return
	}
	rule := rules[i]
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if req.Threshold != nil {
		rule.Threshold = *req.Threshold
	}
	if req.CriticalThreshold != nil {
		rule.CriticalThreshold = *req.CriticalThreshold
	}
	if req.Severity != nil {
		rule.Severity = alerts.Severity(*req.Severity)
	}
	// A duration of seconds is bounded: a year is "never" for a rule, and a
	// huge number must not overflow time.Duration.
	const maxSeconds = 365 * 24 * 3600
	for _, d := range []struct {
		in  *int64
		out *time.Duration
	}{{req.DurationSeconds, &rule.Duration}, {req.RecoverySeconds, &rule.Recovery}, {req.ReminderSeconds, &rule.Reminder}} {
		if d.in == nil {
			continue
		}
		if *d.in < 0 || *d.in > maxSeconds {
			writeJSONErrorCode(w, http.StatusBadRequest, "durations must be between 0 and a year", codeAlertRuleBad)
			return
		}
		*d.out = time.Duration(*d.in) * time.Second
	}
	user, _ := auth.UserFrom(r.Context())
	if err := a.alerts.SetRule(r.Context(), rule, user.Username); err != nil {
		// Validate's messages are about the numbers the person sent.
		writeJSONBody(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "code": codeAlertRuleBad, "args": map[string]any{"detail": err.Error()}})
		return
	}
	a.record(r, user.Username, auth.EventAlertRuleChanged, string(cond), string(cond), auth.CodeAlertRuleChanged,
		"condition", string(cond), "enabled", strconv.FormatBool(rule.Enabled),
		"threshold", strconv.FormatFloat(rule.Threshold, 'f', -1, 64), "critical", strconv.FormatFloat(rule.CriticalThreshold, 'f', -1, 64),
		"duration", strconv.FormatInt(int64(rule.Duration/time.Second), 10), "severity", string(rule.Severity))
	writeJSONBody(w, http.StatusOK, toRuleJSON(rule))
}

func (a alertHandlers) record(r *http.Request, actor, event, target, detail, code string, kv ...string) {
	if a.auth != nil {
		a.auth.RecordCode(r.Context(), actor, event, target, detail, code, kv...)
	}
}

// recordAlertChange writes the audit event of an alert that opened or resolved,
// with the actor "system" (nobody did it: the hub's evaluation did).
func (h *Hub) recordAlertChange(ctx context.Context, c alerts.Change) {
	if h.auth == nil {
		return
	}
	a := c.Alert
	if a.Condition == alerts.UnitsBehind {
		switch c.Kind {
		case alerts.Opened:
			h.auth.RecordText(ctx, auth.SystemActor, auth.EventAlertOpened, a.SubjectName, unitsText(a), auth.CodeAlertUnitsOpened,
				"server", a.SubjectName, "units", a.Args["units"], "command", a.Args["command"])
		case alerts.Resolved:
			h.auth.RecordText(ctx, auth.SystemActor, auth.EventAlertResolved, a.SubjectName, "closed ("+c.Reason+"): "+unitsText(a), auth.CodeAlertUnitsResolved,
				"server", a.SubjectName, "reason", c.Reason, "units", a.Args["units"], "command", a.Args["command"])
		}
		return
	}
	switch c.Kind {
	case alerts.Opened:
		h.auth.RecordCode(ctx, auth.SystemActor, auth.EventAlertOpened, a.SubjectName, string(a.Condition)+" on "+a.SubjectName+" ("+string(a.Severity)+")",
			auth.CodeAlertOpened, "condition", string(a.Condition), "server", a.SubjectName, "severity", string(a.Severity))
	case alerts.Resolved:
		h.auth.RecordCode(ctx, auth.SystemActor, auth.EventAlertResolved, a.SubjectName, string(a.Condition)+" on "+a.SubjectName+": "+c.Reason,
			auth.CodeAlertResolved, "condition", string(a.Condition), "server", a.SubjectName, "reason", c.Reason)
	}
}
