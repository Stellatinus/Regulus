package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/auth"
)

const settingAppsBindAddress = "apps.default_bind_address"

// AppsBindControl serves GET and PUT /api/settings/apps-bind (#988).
type AppsBindControl interface {
	DefaultAppBindAddress(ctx context.Context) string
	SetDefaultAppBindAddress(ctx context.Context, by, addr string) (string, error)
}

var _ AppsBindControl = (*Hub)(nil)

// DefaultAppBindAddress returns the configured default bind address for
// published app ports, or apps.DefaultBindAddress ("127.0.0.1") if unset.
func (h *Hub) DefaultAppBindAddress(ctx context.Context) string {
	raw, ok, err := h.setting(ctx, settingAppsBindAddress)
	if err != nil || !ok {
		return apps.DefaultBindAddress
	}
	norm, err := apps.ValidateBindAddress(raw)
	if err != nil {
		return apps.DefaultBindAddress
	}
	return norm
}

// SetDefaultAppBindAddress validates and persists the default bind address for
// published app ports (#988).
func (h *Hub) SetDefaultAppBindAddress(ctx context.Context, by, addr string) (string, error) {
	norm, err := apps.ValidateBindAddress(addr)
	if err != nil {
		return "", err
	}
	if err := h.putSetting(ctx, settingAppsBindAddress, norm); err != nil {
		return "", err
	}
	if h.auth != nil {
		h.auth.Record(ctx, by, auth.EventAppsBindChanged, "apps", "default_bind_address")
	}
	return norm, nil
}

type appsBindAPI struct {
	ctrl AppsBindControl
}

func (a appsBindAPI) get(w http.ResponseWriter, r *http.Request) {
	addr := apps.DefaultBindAddress
	if a.ctrl != nil {
		addr = a.ctrl.DefaultAppBindAddress(r.Context())
	}
	writeJSONBody(w, http.StatusOK, map[string]string{"bind_address": addr})
}

func (a appsBindAPI) put(w http.ResponseWriter, r *http.Request) {
	if a.ctrl == nil {
		writeJSONBody(w, http.StatusNotFound, map[string]any{"error": "apps bind setting unavailable", "code": "apps_unavailable"})
		return
	}
	var req struct {
		BindAddress string `json:"bind_address"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	if err := dec.Decode(&req); err != nil {
		writeJSONBody(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body", "code": "invalid_request"})
		return
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	norm, err := a.ctrl.SetDefaultAppBindAddress(r.Context(), actor, strings.TrimSpace(req.BindAddress))
	if err != nil {
		writeJSONBody(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "code": "invalid_bind_address"})
		return
	}
	writeJSONBody(w, http.StatusOK, map[string]string{"bind_address": norm})
}
