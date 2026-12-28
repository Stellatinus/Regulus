package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"os"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/netsetup"
)

const codeNetSetupUnavailable = "netsetup_unavailable"

// NetSetupControl serves the guided network setup endpoints (#1345).
type NetSetupControl interface {
	NetSetupState() netsetup.State
	NetSetupValidate(ctx context.Context, req netsetup.Request) netsetup.ValidationResult
	NetSetupApply(ctx context.Context, req netsetup.Request) (netsetup.ValidationResult, error)
}

// NetSetupState returns the current network setup state of the hub.
func (h *Hub) NetSetupState() netsetup.State {
	cfgPath := h.configPath()
	return netsetup.CurrentState(h.cfg, cfgPath, os.Getenv)
}

// NetSetupValidate validates a network configuration without saving it.
func (h *Hub) NetSetupValidate(ctx context.Context, req netsetup.Request) netsetup.ValidationResult {
	return netsetup.Validate(ctx, req, netsetup.Options{DataDir: h.cfg.DataDir})
}

// NetSetupApply validates and writes the network configuration to config.yaml.
func (h *Hub) NetSetupApply(ctx context.Context, req netsetup.Request) (netsetup.ValidationResult, error) {
	return netsetup.Apply(ctx, h.configPath(), req, netsetup.Options{DataDir: h.cfg.DataDir})
}

func (h *Hub) configPath() string {
	if p := os.Getenv("REGULUS_CONFIG"); p != "" {
		return p
	}
	return config.DefaultFile
}

type netSetupHandlers struct {
	ctrl NetSetupControl
	auth *auth.Service
}

func (n netSetupHandlers) get(w http.ResponseWriter, _ *http.Request) {
	if n.ctrl == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "network setup is not available", codeNetSetupUnavailable)
		return
	}
	writeJSONBody(w, http.StatusOK, n.ctrl.NetSetupState())
}

func (n netSetupHandlers) validate(w http.ResponseWriter, r *http.Request) {
	if n.ctrl == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "network setup is not available", codeNetSetupUnavailable)
		return
	}
	var req netsetup.Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid request body", codeInvalidJSON)
		return
	}
	writeJSONBody(w, http.StatusOK, n.ctrl.NetSetupValidate(r.Context(), req))
}

func (n netSetupHandlers) apply(w http.ResponseWriter, r *http.Request) {
	if n.ctrl == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "network setup is not available", codeNetSetupUnavailable)
		return
	}
	var req netsetup.Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid request body", codeInvalidJSON)
		return
	}
	res, err := n.ctrl.NetSetupApply(r.Context(), req)
	if n.auth != nil {
		outcome := "ok"
		if err != nil {
			outcome = "failed"
		}
		n.auth.Record(r.Context(), storeActor(r), "network_setup_updated", res.Request.Mode, outcome)
	}
	if err != nil {
		writeJSONBody(w, http.StatusUnprocessableEntity, map[string]any{
			"error":      err.Error(),
			"validation": res,
		})
		return
	}
	writeJSONBody(w, http.StatusOK, map[string]any{
		"validation":       res,
		"restart_required": true,
	})
}
