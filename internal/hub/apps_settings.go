package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/store"
)

// Codes of the answers of the app settings routes.
const (
	codeAppSettingsUnavailable = "app_settings_unavailable"
	codeAppPortConflict        = "port_conflict"
	codeAppSettingInvalid      = "invalid_setting"
)

const appSettingsNotYet = "app settings are not available yet"

// Audit event for installed app settings changes (#897, SEC-12).
// Records only field names, never values or secrets.
const EventAppSettingsChanged = "app_settings_changed"

var (
	ErrAppSettingsNotFound = errors.New("app settings not found")
	ErrAppPortConflict     = errors.New("port conflicts with another installed app")
	ErrAppSettingsInvalid  = errors.New("invalid app setting value")
)

// AppSettingsField describes one configurable field of an installed app (#897).
type AppSettingsField struct {
	ID               string `json:"id"`
	LabelEN          string `json:"label_en"`
	LabelIT          string `json:"label_it"`
	Type             string `json:"type"` // "text", "port", "secret", "boolean"
	Value            string `json:"value,omitempty"`
	SecretSet        bool   `json:"secret_set,omitempty"`
	RequiresRecreate bool   `json:"requires_recreate,omitempty"`
}

// AppSettingsView is returned by GET /api/apps/{id}/settings (#897).
type AppSettingsView struct {
	ID     string             `json:"id"`
	Kind   string             `json:"kind"` // "store", "custom", "automated"
	Fields []AppSettingsField `json:"fields"`
}

// AppSettingsApplyResult is returned by PUT /api/apps/{id}/settings (#897).
type AppSettingsApplyResult struct {
	ID             string   `json:"id"`
	RecreateNeeded bool     `json:"recreate_needed"`
	ChangedFields  []string `json:"changed_fields"`
}

// AppSettingsStore reads and applies settings for installed apps (#897).
type AppSettingsStore interface {
	GetSettings(ctx context.Context, node, id string) (AppSettingsView, error)
	ApplySettings(ctx context.Context, actor, node, id string, values map[string]string) (AppSettingsApplyResult, error)
}

// MemoryAppSettingsStore is a thread-safe, port-conflict-checking store for
// installed app settings (#897). The hub does not use it: it keeps its state
// only in memory, applies nothing to an app and drops secret values, so it
// only exercises the rules in tests. A store the hub wires must keep settings
// in the database (NODE-6), seal secrets (SEC-6) and apply them to the app.
type MemoryAppSettingsStore struct {
	mu    sync.Mutex
	apps  map[string]AppSettingsView
	ports map[string]map[int]string // node -> port -> appID
	audit func(ctx context.Context, actor, event, target, detail string)
}

// NewMemoryAppSettingsStore creates a MemoryAppSettingsStore.
func NewMemoryAppSettingsStore(audit func(ctx context.Context, actor, event, target, detail string)) *MemoryAppSettingsStore {
	return &MemoryAppSettingsStore{
		apps:  make(map[string]AppSettingsView),
		ports: make(map[string]map[int]string),
		audit: audit,
	}
}

func appSettingsKey(node, id string) string {
	if node == "" {
		node = "local"
	}
	return node + "/" + id
}

// Seed registers an app's initial settings (used at install and in tests).
func (s *MemoryAppSettingsStore) Seed(node string, view AppSettingsView) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if node == "" {
		node = "local"
	}
	// Never store raw secret values in Value on readback (SEC-6).
	clean := AppSettingsView{ID: view.ID, Kind: view.Kind, Fields: make([]AppSettingsField, len(view.Fields))}
	for i, f := range view.Fields {
		if f.Type == "secret" {
			if f.Value != "" {
				f.SecretSet = true
				f.Value = ""
			}
		}
		if f.Type == "port" && f.Value != "" {
			if p, err := strconv.Atoi(f.Value); err == nil && p > 0 {
				if s.ports[node] == nil {
					s.ports[node] = make(map[int]string)
				}
				s.ports[node][p] = view.ID
			}
		}
		clean.Fields[i] = f
	}
	s.apps[appSettingsKey(node, view.ID)] = clean
}

func (s *MemoryAppSettingsStore) GetSettings(_ context.Context, node, id string) (AppSettingsView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.apps[appSettingsKey(node, id)]
	if !ok {
		return AppSettingsView{}, ErrAppSettingsNotFound
	}
	out := AppSettingsView{ID: v.ID, Kind: v.Kind, Fields: append([]AppSettingsField(nil), v.Fields...)}
	for i := range out.Fields {
		if out.Fields[i].Type == "secret" {
			out.Fields[i].Value = ""
		}
	}
	return out, nil
}

func (s *MemoryAppSettingsStore) ApplySettings(ctx context.Context, actor, node, id string, values map[string]string) (AppSettingsApplyResult, error) {
	if node == "" {
		node = "local"
	}
	s.mu.Lock()
	v, ok := s.apps[appSettingsKey(node, id)]
	if !ok {
		s.mu.Unlock()
		return AppSettingsApplyResult{}, ErrAppSettingsNotFound
	}
	updated := append([]AppSettingsField(nil), v.Fields...)
	var changed []string
	recreate := false

	for i, f := range updated {
		newVal, provided := values[f.ID]
		if !provided {
			continue
		}
		switch f.Type {
		case "secret":
			if strings.TrimSpace(newVal) == "" {
				continue
			}
			updated[i].SecretSet = true
			updated[i].Value = ""
			changed = append(changed, f.ID)
			if f.RequiresRecreate {
				recreate = true
			}
		case "port":
			p, err := strconv.Atoi(strings.TrimSpace(newVal))
			if err != nil || p < 1 || p > 65535 {
				s.mu.Unlock()
				return AppSettingsApplyResult{}, fmt.Errorf("%w: %s must be a valid TCP/UDP port (1-65535)", ErrAppSettingsInvalid, f.ID)
			}
			if owner, used := s.ports[node][p]; used && owner != id {
				s.mu.Unlock()
				return AppSettingsApplyResult{}, fmt.Errorf("%w: port %d is already used by %s", ErrAppPortConflict, p, owner)
			}
			if f.Value != strconv.Itoa(p) {
				if oldP, err := strconv.Atoi(f.Value); err == nil && s.ports[node] != nil {
					delete(s.ports[node], oldP)
				}
				if s.ports[node] == nil {
					s.ports[node] = make(map[int]string)
				}
				s.ports[node][p] = id
				updated[i].Value = strconv.Itoa(p)
				changed = append(changed, f.ID)
				if f.RequiresRecreate {
					recreate = true
				}
			}
		default:
			if f.Value != newVal {
				updated[i].Value = newVal
				changed = append(changed, f.ID)
				if f.RequiresRecreate {
					recreate = true
				}
			}
		}
	}
	v.Fields = updated
	s.apps[appSettingsKey(node, id)] = v
	s.mu.Unlock()

	sort.Strings(changed)
	if len(changed) > 0 && s.audit != nil {
		s.audit(ctx, actor, EventAppSettingsChanged, id, "fields: "+strings.Join(changed, ", "))
	}
	return AppSettingsApplyResult{
		ID:             id,
		RecreateNeeded: recreate,
		ChangedFields:  changed,
	}, nil
}

// HubAppSettingsStore is the hub's AppSettingsStore (#897): it reads setting
// definitions from the signed store catalog, persists answers in the replicated
// app_install_answers table (NODE-6, SEC-6), checks port conflicts against
// installed apps on the target node, and audits field names only (SEC-12).
type HubAppSettingsStore struct {
	nodes   AppsNodes
	cat     StoreAppCatalog
	answers *apps.AnswerStore
	audit   func(ctx context.Context, actor, event, target, detail string)
}

// NewHubAppSettingsStore creates a HubAppSettingsStore backed by db.
func NewHubAppSettingsStore(nodes AppsNodes, cat StoreAppCatalog, db *sql.DB, audit func(ctx context.Context, actor, event, target, detail string)) *HubAppSettingsStore {
	return &HubAppSettingsStore{
		nodes:   nodes,
		cat:     cat,
		answers: apps.NewAnswerStore(db),
		audit:   audit,
	}
}

func normSettingsNode(node string) string {
	if node == "" {
		return BuiltinAgentID
	}
	return node
}

func (s *HubAppSettingsStore) findInstalled(ctx context.Context, node, id string) (apps.AppStatus, apps.Overview, error) {
	if s == nil || s.nodes == nil || !apps.ValidID(id) {
		return apps.AppStatus{}, apps.Overview{}, ErrAppSettingsNotFound
	}
	m, err := s.nodes.AppsFor(ctx, node)
	if err != nil || m == nil {
		return apps.AppStatus{}, apps.Overview{}, ErrAppSettingsNotFound
	}
	ov := m.Overview(ctx)
	for _, a := range ov.Apps {
		if a.ID == id {
			return a, ov, nil
		}
	}
	return apps.AppStatus{}, apps.Overview{}, ErrAppSettingsNotFound
}

func (s *HubAppSettingsStore) catalogSpecs(ctx context.Context, cur apps.AppStatus) []store.IndexAppSetting {
	if cur.Custom || s.cat == nil {
		return nil
	}
	catID := cur.CatalogID
	if catID == "" {
		catID = cur.ID
	}
	entry, ok := s.cat.AppCatalogInfo(ctx, catID)
	if !ok {
		return nil
	}
	return entry.Settings
}

func uiFieldType(sp store.IndexAppSetting) string {
	if sp.Type == apps.SettingSecret || sp.Secret != "" {
		return "secret"
	}
	if sp.Target != nil && sp.Target.Port != nil {
		return "port"
	}
	if sp.Type == apps.SettingBool {
		return "boolean"
	}
	return "text"
}

func toCoreSpecs(in []store.IndexAppSetting) []apps.SettingSpec {
	out := make([]apps.SettingSpec, 0, len(in))
	for _, sp := range in {
		var tgt *apps.SettingTarget
		if sp.Target != nil && sp.Target.Port != nil {
			tgt = &apps.SettingTarget{Port: sp.Target.Port}
		}
		out = append(out, apps.SettingSpec{
			ID:       sp.ID,
			Type:     sp.Type,
			Default:  sp.Default,
			Secret:   sp.Secret,
			Required: sp.Required,
			Validate: sp.Validate,
			Choices:  sp.Choices,
			Target:   tgt,
		})
	}
	return out
}

func (s *HubAppSettingsStore) GetSettings(ctx context.Context, node, id string) (AppSettingsView, error) {
	cur, _, err := s.findInstalled(ctx, node, id)
	if err != nil {
		return AppSettingsView{}, err
	}
	kind := "store"
	if cur.Custom {
		kind = "custom"
	}
	specs := s.catalogSpecs(ctx, cur)
	_, saved, secretIDs, hasSaved, _ := s.answers.Load(ctx, normSettingsNode(node), id)

	fields := make([]AppSettingsField, 0, len(specs))
	for _, sp := range specs {
		uiType := uiFieldType(sp)
		var val string
		if uiType != "secret" {
			if hasSaved {
				if v, ok := saved[sp.ID]; ok && v != nil {
					val = fmt.Sprint(v)
				}
			}
			if val == "" && sp.Default != nil {
				val = fmt.Sprint(sp.Default)
			}
		}
		recreate := uiType == "secret" || (sp.Target != nil && (sp.Target.Env != nil || sp.Target.Port != nil))
		fields = append(fields, AppSettingsField{
			ID:               sp.ID,
			LabelEN:          sp.Label.EN,
			LabelIT:          sp.Label.IT,
			Type:             uiType,
			Value:            val,
			SecretSet:        slices.Contains(secretIDs, sp.ID),
			RequiresRecreate: recreate,
		})
	}
	return AppSettingsView{ID: id, Kind: kind, Fields: fields}, nil
}

func (s *HubAppSettingsStore) ApplySettings(ctx context.Context, actor, node, id string, values map[string]string) (AppSettingsApplyResult, error) {
	cur, ov, err := s.findInstalled(ctx, node, id)
	if err != nil {
		return AppSettingsApplyResult{}, err
	}
	specs := s.catalogSpecs(ctx, cur)
	if len(specs) == 0 {
		return AppSettingsApplyResult{ID: id, ChangedFields: []string{}}, nil
	}
	normNode := normSettingsNode(node)
	_, saved, secretIDs, hasSaved, _ := s.answers.Load(ctx, normNode, id)
	merged := make(map[string]any, len(specs))
	if hasSaved {
		for k, v := range saved {
			merged[k] = v
		}
	}
	for _, secID := range secretIDs {
		merged[secID] = true
	}

	var changed []string
	recreate := false
	for _, sp := range specs {
		raw, provided := values[sp.ID]
		if !provided {
			continue
		}
		uiType := uiFieldType(sp)
		switch uiType {
		case "secret":
			if strings.TrimSpace(raw) == "" {
				continue
			}
			merged[sp.ID] = true
			changed = append(changed, sp.ID)
			recreate = true
		case "port":
			p, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil || p < 1 || p > 65535 {
				return AppSettingsApplyResult{}, fmt.Errorf("%w: %s must be a valid TCP/UDP port (1-65535)", ErrAppSettingsInvalid, sp.ID)
			}
			pStr := strconv.Itoa(p)
			for _, other := range ov.Apps {
				if other.ID == id {
					continue
				}
				for _, op := range other.Ports {
					if op.Host == pStr {
						return AppSettingsApplyResult{}, fmt.Errorf("%w: port %d is already used by %s", ErrAppPortConflict, p, other.ID)
					}
				}
			}
			if fmt.Sprint(merged[sp.ID]) != pStr {
				merged[sp.ID] = p
				changed = append(changed, sp.ID)
				recreate = true
			}
		case "boolean":
			trimmed := strings.TrimSpace(raw)
			if trimmed != "true" && trimmed != "false" {
				return AppSettingsApplyResult{}, fmt.Errorf("%w: %s must be true or false", ErrAppSettingsInvalid, sp.ID)
			}
			bVal := trimmed == "true"
			if prev, ok := merged[sp.ID].(bool); !ok || prev != bVal {
				merged[sp.ID] = bVal
				changed = append(changed, sp.ID)
				if sp.Target != nil && sp.Target.Env != nil {
					recreate = true
				}
			}
		default:
			var parsed any = raw
			if sp.Type == apps.SettingNumber {
				n, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
				if err != nil {
					return AppSettingsApplyResult{}, fmt.Errorf("%w: %s must be a number", ErrAppSettingsInvalid, sp.ID)
				}
				parsed = n
			}
			if fmt.Sprint(merged[sp.ID]) != fmt.Sprint(parsed) {
				merged[sp.ID] = parsed
				changed = append(changed, sp.ID)
				if sp.Target != nil && sp.Target.Env != nil {
					recreate = true
				}
			}
		}
	}

	ver := cur.Version
	if ver == "" {
		ver = "0.0.0"
	}
	if err := s.answers.Save(ctx, normNode, id, ver, merged, toCoreSpecs(specs)); err != nil {
		return AppSettingsApplyResult{}, fmt.Errorf("%w: %v", ErrAppSettingsInvalid, err)
	}
	sort.Strings(changed)
	if len(changed) > 0 && s.audit != nil {
		s.audit(ctx, actor, EventAppSettingsChanged, id, "fields: "+strings.Join(changed, ", "))
	}
	return AppSettingsApplyResult{
		ID:             id,
		RecreateNeeded: recreate,
		ChangedFields:  changed,
	}, nil
}

func appsSettingsGetHandler(st AppSettingsStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if st == nil {
			writeJSONErrorCode(w, http.StatusServiceUnavailable, appSettingsNotYet, codeAppSettingsUnavailable)
			return
		}
		v, err := st.GetSettings(r.Context(), appsNode(r), r.PathValue("id"))
		if err != nil {
			if errors.Is(err, ErrAppSettingsNotFound) {
				writeJSONError(w, http.StatusNotFound, err.Error())
				return
			}
			writeJSONError(w, http.StatusInternalServerError, "cannot load app settings")
			return
		}
		writeJSONBody(w, http.StatusOK, v)
	}
}

func appsSettingsPutHandler(st AppSettingsStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if st == nil {
			writeJSONErrorCode(w, http.StatusServiceUnavailable, appSettingsNotYet, codeAppSettingsUnavailable)
			return
		}
		var req struct {
			Values map[string]string `json:"values"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "invalid JSON", codeInvalidJSON)
			return
		}
		user, _ := auth.UserFrom(r.Context())
		res, err := st.ApplySettings(r.Context(), user.Username, appsNode(r), r.PathValue("id"), req.Values)
		switch {
		case err == nil:
			writeJSONBody(w, http.StatusOK, res)
		case errors.Is(err, ErrAppSettingsNotFound):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, ErrAppPortConflict):
			writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeAppPortConflict)
		case errors.Is(err, ErrAppSettingsInvalid):
			writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), codeAppSettingInvalid)
		default:
			writeJSONError(w, http.StatusInternalServerError, "cannot apply app settings")
		}
	}
}
