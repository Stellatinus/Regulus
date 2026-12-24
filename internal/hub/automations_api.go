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
	if enabled && a.engine != nil {
		existing, err := a.store.Get(r.Context(), id)
		if errors.Is(err, automation.ErrNotFound) {
			writeAutomationError(w, http.StatusNotFound, "automation_not_found", automation.ErrNotFound.Error())
			return
		}
		if err != nil {
			http.Error(w, "could not read automation", http.StatusInternalServerError)
			return
		}
		if err := a.engine.CheckRequirements(r.Context(), existing.Definition); err != nil {
			writeAutomationError(w, http.StatusConflict, "requirement_check_failed", err.Error())
			return
		}
	}
	rec, err := a.store.SetEnabled(r.Context(), id, enabled)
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
