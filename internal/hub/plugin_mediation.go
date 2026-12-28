package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// pluginMediation serves Host API counters, effect records (#1128), and
// folder grant approvals (#1127) for installed hub plugins.
type pluginMediation struct {
	db              *sql.DB
	auth            *auth.Service
	pluginsDir      string
	grantsDir       string
	helperSock      string
	reload          func()
	inverseHandlers map[string]func(ctx context.Context, targetID string) error
}

// RecordCall records a mediated Host API call or denial and writes an audit
// entry at most once per plugin and operation per hour when denied (SEC-12).
func (m *pluginMediation) RecordCall(ctx context.Context, pluginID, op string, allowed bool) {
	if m == nil || m.db == nil || pluginID == "" || op == "" {
		return
	}
	auditNeeded, deniedCount, err := storage.RecordPluginAPICall(ctx, m.db, pluginID, op, allowed, time.Now().UTC())
	if err != nil {
		return
	}
	if !allowed && auditNeeded && m.auth != nil {
		actor := ""
		if u, ok := auth.UserFrom(ctx); ok {
			actor = u.Username
		}
		m.auth.RecordCode(ctx, actor, auth.EventPluginPermissionDenied, pluginID,
			fmt.Sprintf("denied %s (%d)", op, deniedCount),
			auth.CodePluginPermissionDenied,
			"op", op, "denied_count", fmt.Sprintf("%d", deniedCount))
	}
}

// RecordEffect records an external effect created by a plugin via the Host API.
func (m *pluginMediation) RecordEffect(ctx context.Context, pluginID, op, targetID, inverseOp string) (storage.PluginEffect, error) {
	if m == nil || m.db == nil {
		return storage.PluginEffect{}, errors.New("mediation storage unavailable")
	}
	return storage.RecordPluginEffect(ctx, m.db, pluginID, op, targetID, inverseOp, time.Now().UTC())
}

// mediationHandler serves GET /api/plugins/{id}/mediation (#1128).
func (m *pluginMediation) mediationHandler(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !plugin.ValidID(id) {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid plugin id", "invalid_plugin_id")
		return
	}
	if m == nil || m.db == nil {
		writeJSONBody(w, http.StatusOK, map[string]any{
			"counters":    []storage.PluginAPICounter{},
			"effects":     []storage.PluginEffect{},
			"effects_cap": storage.MaxPluginEffectsPerPlugin,
		})
		return
	}
	counters, effects, err := storage.ListPluginMediation(r.Context(), m.db, id)
	if err != nil {
		writeInternal(w)
		return
	}
	writeJSONBody(w, http.StatusOK, map[string]any{
		"counters":    counters,
		"effects":     effects,
		"effects_cap": storage.MaxPluginEffectsPerPlugin,
	})
}

// undoEffectHandler serves POST /api/plugins/{id}/effects/{effectId}/undo (#1128).
func (m *pluginMediation) undoEffectHandler(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	effectID := r.PathValue("effectId")
	if !plugin.ValidID(id) || effectID == "" {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid plugin or effect id", "invalid_plugin_id")
		return
	}
	if m == nil || m.db == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "effect not found", "effect_not_found")
		return
	}
	eff, err := storage.GetPluginEffect(r.Context(), m.db, id, effectID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSONErrorCode(w, http.StatusNotFound, "effect not found", "effect_not_found")
			return
		}
		writeInternal(w)
		return
	}
	// Without something that runs the inverse, nothing would be undone: refuse
	// and keep the record (UX-2).
	fn := m.inverseHandlers[eff.InverseOp]
	if fn == nil {
		writeJSONErrorCode(w, http.StatusConflict, "this effect cannot be undone", "effect_not_invertible")
		return
	}
	if err := fn(r.Context(), eff.TargetID); err != nil {
		writeJSONErrorCode(w, http.StatusBadGateway, err.Error(), "inverse_failed")
		return
	}
	if err := storage.DeletePluginEffect(r.Context(), m.db, id, effectID); err != nil {
		writeInternal(w)
		return
	}
	if m.auth != nil {
		u, _ := auth.UserFrom(r.Context())
		m.auth.RecordCode(r.Context(), u.Username, auth.EventPluginEffectUndone, id, eff.InverseOp+" "+eff.TargetID, auth.CodePluginEffectUndone,
			"op", eff.Op, "inverse_op", eff.InverseOp, "target_id", eff.TargetID)
	}
	writeJSONBody(w, http.StatusOK, map[string]any{"undone": effectID, "inverse_op": eff.InverseOp, "target_id": eff.TargetID})
}

func (m *pluginMediation) loadInstalledManifest(id string) (plugin.Manifest, error) {
	if m.pluginsDir == "" {
		return plugin.Manifest{}, os.ErrNotExist
	}
	found, _, err := plugin.Discover(m.pluginsDir)
	if err != nil {
		return plugin.Manifest{}, err
	}
	for _, f := range found {
		if f.Manifest.ID == id {
			return f.Manifest, nil
		}
	}
	// Fall back to direct manifest read if current symlink exists without Discover match.
	p := filepath.Join(m.pluginsDir, id, plugin.CurrentName, plugin.ManifestName)
	f, err := os.Open(p)
	if err != nil {
		return plugin.Manifest{}, err
	}
	defer func() { _ = f.Close() }()
	return plugin.ParseInstalledManifest(f)
}

// grantsGetHandler serves GET /api/plugins/{id}/grants (#1127).
func (m *pluginMediation) grantsGetHandler(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !plugin.ValidID(id) {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid plugin id", "invalid_plugin_id")
		return
	}
	manifest, err := m.loadInstalledManifest(id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONErrorCode(w, http.StatusNotFound, "plugin not found", codePluginNotFound)
			return
		}
		writeInternal(w)
		return
	}
	var approvedPtr *plugin.ApprovedGrantsRecord
	if m.grantsDir != "" {
		if rec, rerr := plugin.ReadApprovedGrants(m.grantsDir, id); rerr == nil {
			approvedPtr = &rec
		}
	}
	missing := plugin.MissingGrants(manifest, approvedPtr)
	if missing == nil {
		missing = []string{}
	}
	requested := manifest.FolderGrants
	if requested == nil {
		requested = []plugin.FolderGrant{}
	}
	writeJSONBody(w, http.StatusOK, map[string]any{
		"plugin_id":        id,
		"version":          manifest.Version,
		"limits":           manifest.Limits,
		"requested":        requested,
		"approved":         approvedPtr,
		"missing":          missing,
		"pending_approval": len(missing) > 0,
	})
}

// grantsApproveHandler serves POST /api/plugins/{id}/grants/approve (#1127).
func (m *pluginMediation) grantsApproveHandler(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !plugin.ValidID(id) {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid plugin id", "invalid_plugin_id")
		return
	}
	var body struct {
		Grants []string `json:"grants,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid JSON", codeInvalidJSON)
		return
	}
	u, _ := auth.UserFrom(r.Context())

	var rec plugin.ApprovedGrantsRecord
	if m.helperSock != "" {
		c := roothelper.NewClient(m.helperSock)
		resp, err := c.Call(r.Context(), plugin.OpPluginApproveGrants, id, struct {
			Actor  string   `json:"actor,omitempty"`
			Grants []string `json:"grants,omitempty"`
		}{Actor: u.Username, Grants: body.Grants})
		if err != nil {
			writeJSONErrorCode(w, http.StatusBadGateway, "the root helper cannot be reached", "helper_unavailable")
			return
		}
		if !resp.OK {
			writeJSONErrorCode(w, http.StatusBadRequest, resp.Message, "grants_invalid")
			return
		}
		if len(resp.Data) > 0 {
			if err := json.Unmarshal(resp.Data, &rec); err != nil {
				writeInternal(w)
				return
			}
		}
	} else {
		manifest, err := m.loadInstalledManifest(id)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				writeJSONErrorCode(w, http.StatusNotFound, "plugin not found", codePluginNotFound)
				return
			}
			writeInternal(w)
			return
		}
		rec, err = plugin.ApproveGrantsFromManifest(m.grantsDir, manifest, u.Username, body.Grants)
		if err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), "grants_invalid")
			return
		}
	}

	if m.auth != nil {
		m.auth.RecordCode(r.Context(), u.Username, auth.EventPluginGrantsApproved, id, "approved folder grants", auth.CodePluginGrantsApproved)
	}
	if m.reload != nil {
		m.reload()
	}
	writeJSONBody(w, http.StatusOK, map[string]any{"approved": true, "record": rec})
}
