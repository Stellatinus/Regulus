package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/store"
)

const (
	settingFeaturePlugins     = "feature.plugins"
	settingFeatureApps        = "feature.apps"
	settingFeatureAutomations = "feature.automations"
)

var (
	errFeatureSetInFile = errors.New("set in configuration file")
	errFeatureBusy      = errors.New("feature operation in progress")
)

// FeatureState is the state of one hub-wide feature switch (#474, #1138).
type FeatureState struct {
	Enabled bool   `json:"enabled"`
	Source  string `json:"source"`
	Reason  string `json:"reason,omitempty"`
}

// FeaturesResponse is returned by GET and PUT /api/settings/features.
type FeaturesResponse struct {
	Plugins     FeatureState `json:"plugins"`
	Apps        FeatureState `json:"apps"`
	Automations FeatureState `json:"automations"`
}

// FeaturesControl serves GET and PUT /api/settings/features.
type FeaturesControl interface {
	Features(ctx context.Context) (FeaturesResponse, error)
	SetFeatures(ctx context.Context, by string, patch map[string]bool) (FeaturesResponse, error)
}

// featureBusyChecker is an optional interface for tests or runtimes to report
// whether a plugin or app install/update is currently in progress.
type featureBusyChecker interface {
	FeatureBusy(name string) bool
}

var _ FeaturesControl = (*Hub)(nil)

func (h *Hub) Features(ctx context.Context) (FeaturesResponse, error) {
	h.featuresMu.Lock()
	defer h.featuresMu.Unlock()
	return h.readFeaturesLocked(ctx)
}

func (h *Hub) SetFeatures(ctx context.Context, by string, patch map[string]bool) (FeaturesResponse, error) {
	h.featuresMu.Lock()
	defer h.featuresMu.Unlock()

	if len(patch) == 0 {
		return FeaturesResponse{}, errors.New("no feature switches given")
	}
	for k := range patch {
		switch k {
		case "plugins", "apps", "automations":
		default:
			return FeaturesResponse{}, errors.New("unknown feature switch: " + k)
		}
	}

	// Refuse any key overridden in config.yaml or environment (ARCH-9).
	if _, ok := patch["plugins"]; ok && h.cfg.Features.Plugins != nil {
		return FeaturesResponse{}, errFeatureSetInFile
	}
	if _, ok := patch["apps"]; ok && h.cfg.Features.Apps != nil {
		return FeaturesResponse{}, errFeatureSetInFile
	}
	if _, ok := patch["automations"]; ok && h.cfg.Features.Automations != nil {
		return FeaturesResponse{}, errFeatureSetInFile
	}

	// Refuse while an install/update of that feature is in progress (ENG-5).
	if _, ok := patch["plugins"]; ok && h.isPluginsBusy() {
		return FeaturesResponse{}, errFeatureBusy
	}
	if _, ok := patch["apps"]; ok && h.isAppsBusy() {
		return FeaturesResponse{}, errFeatureBusy
	}

	// Ensure absent keys are seeded before applying the patch so untouched keys
	// preserve their one-time initial state (UPD-6).
	cur, err := h.readFeaturesLocked(ctx)
	if err != nil {
		return FeaturesResponse{}, err
	}

	var changed []string
	if v, ok := patch["plugins"]; ok {
		if err := h.putSetting(ctx, settingFeaturePlugins, strconv.FormatBool(v)); err != nil {
			return FeaturesResponse{}, err
		}
		if cur.Plugins.Enabled != v || cur.Plugins.Source != "database" {
			changed = append(changed, "plugins")
		}
	}
	if v, ok := patch["apps"]; ok {
		if err := h.putSetting(ctx, settingFeatureApps, strconv.FormatBool(v)); err != nil {
			return FeaturesResponse{}, err
		}
		if cur.Apps.Enabled != v || cur.Apps.Source != "database" {
			changed = append(changed, "apps")
		}
	}
	if v, ok := patch["automations"]; ok {
		if err := h.putSetting(ctx, settingFeatureAutomations, strconv.FormatBool(v)); err != nil {
			return FeaturesResponse{}, err
		}
		if cur.Automations.Enabled != v || cur.Automations.Source != "database" {
			changed = append(changed, "automations")
		}
	}

	if len(changed) > 0 && h.auth != nil {
		sort.Strings(changed)
		// Record only the names of the switches changed, never values (SEC-12).
		h.auth.Record(ctx, by, auth.EventFeaturesChanged, "features", strings.Join(changed, ", "))
	}

	return h.readFeaturesLocked(ctx)
}

func (h *Hub) readFeaturesLocked(ctx context.Context) (FeaturesResponse, error) {
	plugins, err := h.readOneFeatureLocked(ctx, settingFeaturePlugins, h.cfg.Features.Plugins, func() bool {
		if h.cfg.PluginsDir != "" && len(plugin.ListInstalled(h.cfg.PluginsDir)) > 0 {
			return true
		}
		return true // default is on
	})
	if err != nil {
		return FeaturesResponse{}, err
	}
	if plugins.Enabled && h.cfg.PluginsDir == "" {
		plugins.Reason = "no plugins folder is configured"
	}

	appsState, err := h.readOneFeatureLocked(ctx, settingFeatureApps, h.cfg.Features.Apps, func() bool {
		return h.hasInstalledApps(ctx)
	})
	if err != nil {
		return FeaturesResponse{}, err
	}

	automations, err := h.readOneFeatureLocked(ctx, settingFeatureAutomations, h.cfg.Features.Automations, func() bool {
		return false
	})
	if err != nil {
		return FeaturesResponse{}, err
	}

	return FeaturesResponse{
		Plugins:     plugins,
		Apps:        appsState,
		Automations: automations,
	}, nil
}

func (h *Hub) readOneFeatureLocked(ctx context.Context, key string, fileVal *bool, initial func() bool) (FeatureState, error) {
	if fileVal != nil {
		return FeatureState{Enabled: *fileVal, Source: "file"}, nil
	}
	raw, ok, err := h.setting(ctx, key)
	if err != nil {
		return FeatureState{}, err
	}
	if !ok {
		v := initial()
		if err := h.putSetting(ctx, key, "default:"+strconv.FormatBool(v)); err != nil {
			return FeatureState{}, err
		}
		return FeatureState{Enabled: v, Source: "default"}, nil
	}
	if rest, isDefault := strings.CutPrefix(raw, "default:"); isDefault {
		v, err := strconv.ParseBool(rest)
		if err != nil {
			return FeatureState{Enabled: false, Source: "default"}, nil
		}
		return FeatureState{Enabled: v, Source: "default"}, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return FeatureState{Enabled: false, Source: "database"}, nil
	}
	return FeatureState{Enabled: v, Source: "database"}, nil
}

func (h *Hub) hasInstalledApps(ctx context.Context) bool {
	m, err := h.AppsFor(ctx, BuiltinAgentID)
	if err != nil || m == nil {
		return false
	}
	ov := m.Overview(ctx)
	return len(ov.Apps) > 0
}

func (h *Hub) isPluginsBusy() bool {
	if h.pluginInstaller != nil {
		if p, has := h.pluginInstaller.Progress(); has && p.State == "running" {
			return true
		}
	}
	return false
}

func (h *Hub) isAppsBusy() bool {
	return h.appsBusy.Load()
}

// setAppsBusy is used by app install/update/remove operations (and tests).
func (h *Hub) setAppsBusy(busy bool) {
	h.appsBusy.Store(busy)
}

var _ = store.ErrCodeBusy
var _ atomic.Bool

type featuresAPI struct {
	ctrl FeaturesControl
	busy featureBusyChecker
}

func (a featuresAPI) get(w http.ResponseWriter, r *http.Request) {
	if a.ctrl == nil {
		writeJSONBody(w, http.StatusNotFound, map[string]any{"error": "feature switches are not available", "code": "features_unavailable"})
		return
	}
	res, err := a.ctrl.Features(r.Context())
	if err != nil {
		writeJSONBody(w, http.StatusInternalServerError, map[string]any{"error": "could not read feature switches", "code": "features_error"})
		return
	}
	writeJSONBody(w, http.StatusOK, res)
}

func (a featuresAPI) put(w http.ResponseWriter, r *http.Request) {
	if a.ctrl == nil {
		writeJSONBody(w, http.StatusNotFound, map[string]any{"error": "feature switches are not available", "code": "features_unavailable"})
		return
	}
	var raw map[string]any
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	if err := dec.Decode(&raw); err != nil || len(raw) == 0 {
		writeJSONBody(w, http.StatusBadRequest, map[string]any{"error": "expected a JSON object of feature switches", "code": "invalid_request"})
		return
	}
	patch := make(map[string]bool, len(raw))
	for k, v := range raw {
		switch k {
		case "plugins", "apps", "automations":
		default:
			writeJSONBody(w, http.StatusBadRequest, map[string]any{"error": "unknown feature switch", "code": "unknown_feature"})
			return
		}
		b, ok := v.(bool)
		if !ok {
			writeJSONBody(w, http.StatusBadRequest, map[string]any{"error": "feature switch value must be a boolean", "code": "invalid_request"})
			return
		}
		patch[k] = b
	}
	if a.busy != nil {
		for k := range patch {
			if a.busy.FeatureBusy(k) {
				writeJSONBody(w, http.StatusConflict, map[string]any{"error": "an installation or update is in progress", "code": "busy"})
				return
			}
		}
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	res, err := a.ctrl.SetFeatures(r.Context(), actor, patch)
	if err != nil {
		switch {
		case errors.Is(err, errFeatureSetInFile):
			writeJSONBody(w, http.StatusConflict, map[string]any{"error": "feature switch is set in the configuration file", "code": "set_in_file"})
		case errors.Is(err, errFeatureBusy):
			writeJSONBody(w, http.StatusConflict, map[string]any{"error": "an installation or update is in progress", "code": "busy"})
		default:
			writeJSONBody(w, http.StatusInternalServerError, map[string]any{"error": "could not save feature switches", "code": "features_error"})
		}
		return
	}
	writeJSONBody(w, http.StatusOK, res)
}
