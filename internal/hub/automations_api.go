package hub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/automation"
)

// AutomationStore serves the hub's automation endpoints (#1167, #1168).
type AutomationStore interface {
	List(ctx context.Context) ([]automation.Record, error)
	Get(ctx context.Context, id string) (automation.Record, error)
	Create(ctx context.Context, owner string, def automation.Definition) (automation.Record, error)
	Update(ctx context.Context, owner string, def automation.Definition) (automation.Record, []string, error)
	Delete(ctx context.Context, id string) error
	SetEnabled(ctx context.Context, id string, enabled bool) (automation.Record, error)
	Enable(ctx context.Context, id string, seen time.Time) (automation.Record, error)
	ListRuns(ctx context.Context, automationID string, limit int) ([]automation.Run, error)
}

type automationsAPI struct {
	store  AutomationStore
	engine *automation.Engine
	stepUp func(http.Handler) http.Handler
	audit  func(ctx context.Context, actor, event, target, detail string)
}

func (a automationsAPI) list(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		http.Error(w, "automations store not available", http.StatusServiceUnavailable)
		return
	}
	recs, err := a.store.List(r.Context())
	if err != nil {
		http.Error(w, "could not list automations", http.StatusInternalServerError)
		return
	}
	if recs == nil {
		recs = []automation.Record{}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"automations": recs})
}

func (a automationsAPI) get(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		http.Error(w, "automations store not available", http.StatusServiceUnavailable)
		return
	}
	rec, err := a.store.Get(r.Context(), r.PathValue("id"))
	if errors.Is(err, automation.ErrNotFound) {
		http.Error(w, "automation not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "could not read automation", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(rec)
}

func (a automationsAPI) create(w http.ResponseWriter, r *http.Request) { a.save(w, r, "") }

func (a automationsAPI) update(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if a.store != nil && a.stepUp != nil {
		if existing, err := a.store.Get(r.Context(), id); err == nil && existing.Definition.Enabled {
			a.stepUp(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a.save(w, r, id)
			})).ServeHTTP(w, r)
			return
		}
	}
	a.save(w, r, id)
}

// save creates a draft, or updates the one of pathID.
func (a automationsAPI) save(w http.ResponseWriter, r *http.Request, pathID string) {
	if a.store == nil {
		http.Error(w, "automations store not available", http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, automation.MaxDefinitionBytes+1))
	if err != nil {
		http.Error(w, "could not read request body", http.StatusBadRequest)
		return
	}
	if len(body) > automation.MaxDefinitionBytes {
		http.Error(w, "automation definition too large", http.StatusRequestEntityTooLarge)
		return
	}
	def, err := automation.Parse(body)
	if err != nil {
		writeAutomationError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if pathID != "" {
		def.ID = pathID
	}
	def.Enabled = false
	if errs := automation.Validate(def); len(errs) > 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":   errs[0].Code,
			"error":  errs[0].Error(),
			"errors": errs,
		})
		return
	}
	owner := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		owner = u.Username
	}
	var rec automation.Record
	var changed []string
	if pathID == "" {
		if rec, err = a.store.Create(r.Context(), owner, def); err == nil {
			changed = automation.ChangedFields(automation.Definition{}, rec.Definition)
		}
	} else {
		rec, changed, err = a.store.Update(r.Context(), owner, def)
	}
	switch {
	case errors.Is(err, automation.ErrNotFound):
		writeAutomationError(w, http.StatusNotFound, "automation_not_found", automation.ErrNotFound.Error())
		return
	case errors.Is(err, automation.ErrExists):
		writeAutomationError(w, http.StatusConflict, "automation_exists", automation.ErrExists.Error())
		return
	case errors.Is(err, automation.ErrTooManyAutomations):
		writeAutomationError(w, http.StatusConflict, "too_many_automations", automation.ErrTooManyAutomations.Error())
		return
	case err != nil:
		http.Error(w, "could not save automation", http.StatusInternalServerError)
		return
	}
	if a.audit != nil {
		detail := "fields: none"
		if len(changed) > 0 {
			detail = "fields: " + strings.Join(changed, ", ")
		}
		a.audit(r.Context(), owner, "automation_saved", rec.Definition.ID, detail)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(rec)
}

func (a automationsAPI) del(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		http.Error(w, "automations store not available", http.StatusServiceUnavailable)
		return
	}
	id := r.PathValue("id")
	if err := a.store.Delete(r.Context(), id); errors.Is(err, automation.ErrNotFound) {
		http.Error(w, "automation not found", http.StatusNotFound)
		return
	} else if err != nil {
		http.Error(w, "could not delete automation", http.StatusInternalServerError)
		return
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	if a.audit != nil {
		a.audit(r.Context(), actor, "automation_deleted", id, "")
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"deleted": id})
}

func (a automationsAPI) enable(w http.ResponseWriter, r *http.Request) {
	a.setEnabled(w, r, true)
}

func (a automationsAPI) disable(w http.ResponseWriter, r *http.Request) {
	a.setEnabled(w, r, false)
}

func (a automationsAPI) setEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	if a.store == nil {
		http.Error(w, "automations store not available", http.StatusServiceUnavailable)
		return
	}
	id := r.PathValue("id")
	var rec automation.Record
	var err error
	if enabled {
		var ok bool
		if rec, ok = a.enableChecked(w, r, id); !ok {
			return
		}
	} else {
		rec, err = a.store.SetEnabled(r.Context(), id, false)
	}
	if errors.Is(err, automation.ErrNotFound) {
		writeAutomationError(w, http.StatusNotFound, "automation_not_found", automation.ErrNotFound.Error())
		return
	}
	if err != nil {
		http.Error(w, "could not update automation state", http.StatusInternalServerError)
		return
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	if a.audit != nil {
		event := "automation_disabled"
		detail := ""
		if enabled {
			event = "automation_enabled"
			detail = formatPermissionsDetail(automation.RequiredPermissions(rec.Definition))
		}
		a.audit(r.Context(), actor, event, rec.Definition.ID, detail)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(rec)
}

// enableChecked enables the automation after checking what enabling it
// approves (SEC-4, SEC-5): it answers the request itself when it refuses. The
// body may name the updated_at of the record the person looked at.
func (a automationsAPI) enableChecked(w http.ResponseWriter, r *http.Request, id string) (automation.Record, bool) {
	var none automation.Record
	var body struct {
		UpdatedAt *time.Time `json:"updated_at"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeAutomationError(w, http.StatusBadRequest, "invalid_json", "the request body is not valid JSON")
		return none, false
	}
	fail := func(err error) (automation.Record, bool) {
		switch {
		case errors.Is(err, automation.ErrNotFound):
			writeAutomationError(w, http.StatusNotFound, "automation_not_found", automation.ErrNotFound.Error())
		case errors.Is(err, automation.ErrChanged):
			writeAutomationError(w, http.StatusConflict, "automation_changed", automation.ErrChanged.Error())
		default:
			http.Error(w, "could not update automation state", http.StatusInternalServerError)
		}
		return none, false
	}
	existing, err := a.store.Get(r.Context(), id)
	if err != nil {
		return fail(err)
	}
	if body.UpdatedAt != nil && !body.UpdatedAt.Equal(existing.UpdatedAt) {
		return fail(automation.ErrChanged)
	}
	def := existing.Definition
	if !automation.TriggerAvailable(def.Trigger) {
		writeAutomationError(w, http.StatusConflict, "trigger_not_available", "this hub has no source for the trigger "+def.Trigger.Kind)
		return none, false
	}
	// Nobody enables what they could not do by hand.
	if u, ok := auth.UserFrom(r.Context()); ok {
		for _, p := range automation.RequiredPermissions(def) {
			if !u.Can(p) {
				writeAutomationError(w, http.StatusForbidden, "enable_permission_denied", "enabling this automation needs the permission "+p)
				return none, false
			}
		}
		if a.engine != nil && !a.engine.OwnerActive(r.Context(), existing.Owner) {
			writeAutomationError(w, http.StatusConflict, "owner_unavailable", "the account that saved this automation is gone or disabled: save it again")
			return none, false
		}
	}
	// Nothing runs a transfer yet: enabling would skip the step (UX-2).
	if len(def.Transfers) > 0 {
		writeAutomationError(w, http.StatusConflict, "transfers_not_supported", "transfers between nodes are not run yet")
		return none, false
	}
	if a.engine != nil {
		if err := a.engine.CheckRequirements(r.Context(), def); err != nil {
			writeAutomationError(w, http.StatusConflict, "requirement_check_failed", err.Error())
			return none, false
		}
	}
	rec, err := a.store.Enable(r.Context(), id, existing.UpdatedAt)
	if err != nil {
		return fail(err)
	}
	return rec, true
}

func (a automationsAPI) dryRun(w http.ResponseWriter, r *http.Request) {
	if a.engine == nil || a.store == nil {
		http.Error(w, "automations runtime not available", http.StatusServiceUnavailable)
		return
	}
	var def automation.Definition
	body, err := io.ReadAll(io.LimitReader(r.Body, automation.MaxDefinitionBytes+1))
	if err != nil {
		http.Error(w, "could not read request body", http.StatusBadRequest)
		return
	}
	if len(body) > automation.MaxDefinitionBytes {
		http.Error(w, "automation definition too large", http.StatusRequestEntityTooLarge)
		return
	}
	if trimmed := strings.TrimSpace(string(body)); trimmed != "" && trimmed != "{}" {
		def, err = automation.Parse(body)
		if err != nil {
			writeAutomationError(w, http.StatusBadRequest, "invalid_json", err.Error())
			return
		}
	} else {
		rec, err := a.store.Get(r.Context(), r.PathValue("id"))
		if errors.Is(err, automation.ErrNotFound) {
			writeAutomationError(w, http.StatusNotFound, "automation_not_found", automation.ErrNotFound.Error())
			return
		}
		if err != nil {
			http.Error(w, "could not read automation", http.StatusInternalServerError)
			return
		}
		def = rec.Definition
	}
	rep := a.engine.DryRun(r.Context(), def, time.Now())
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(rep)
}

func (a automationsAPI) runs(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		http.Error(w, "automations store not available", http.StatusServiceUnavailable)
		return
	}
	id := r.PathValue("id")
	if _, err := a.store.Get(r.Context(), id); errors.Is(err, automation.ErrNotFound) {
		writeAutomationError(w, http.StatusNotFound, "automation_not_found", automation.ErrNotFound.Error())
		return
	} else if err != nil {
		http.Error(w, "could not read automation", http.StatusInternalServerError)
		return
	}
	runs, err := a.store.ListRuns(r.Context(), id, automation.MaxRunsPerAutomation)
	if err != nil {
		http.Error(w, "could not list automation runs", http.StatusInternalServerError)
		return
	}
	if runs == nil {
		runs = []automation.Run{}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"runs": runs})
}

func writeAutomationError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "error": msg})
}
