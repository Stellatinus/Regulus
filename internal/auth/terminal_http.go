package auth

import (
	"context"
	"fmt"
	"net/http"
)

// The terminal over plain HTTP (the "Security" category of Settings).
//
// The terminal refuses a browser that is not on HTTPS and not on the hub
// machine (docs/node-access.md, "Browser side"). An administrator who has no
// certificate can turn that refusal off here, knowing that terminal input and
// output, and the one-time ticket, then cross the network in clear text. It is
// off until somebody turns it on, and turning it on is audited.

const terminalOverHTTPSetting = "terminal_over_http"

// EventTerminalOverHTTPChange is audited whenever the setting changes; the
// detail is "on" or "off".
const EventTerminalOverHTTPChange = "terminal_over_http_changed"

// TerminalOverHTTP reports whether the terminal may be opened from a browser
// that is on plain HTTP.
func (s *Service) TerminalOverHTTP() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.terminalHTTP
}

// SetTerminalOverHTTP turns the terminal over plain HTTP on or off.
func (s *Service) SetTerminalOverHTTP(ctx context.Context, by User, on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	if err := s.store.putSetting(ctx, terminalOverHTTPSetting, v); err != nil {
		return err
	}
	s.mu.Lock()
	s.terminalHTTP = on
	s.mu.Unlock()
	s.audit(ctx, by.Username, EventTerminalOverHTTPChange, "", v)
	return nil
}

func (s *Service) loadTerminalOverHTTP(ctx context.Context) error {
	v, ok, err := s.store.setting(ctx, terminalOverHTTPSetting)
	if err != nil {
		return fmt.Errorf("read terminal over HTTP setting: %w", err)
	}
	s.terminalHTTP = ok && v == "on"
	return nil
}

// hubSecurityRoutes are the routes of the Security category of Settings. Seeing
// the state needs settings.view; changing it needs users.manage and a recent
// proof of the password, like the two-factor policy.
//
//	GET /api/settings/terminal-http  whether the terminal works over plain HTTP
//	PUT /api/settings/terminal-http  change that
func hubSecurityRoutes(s *Service) []Route {
	return []Route{
		{"GET /api/settings/terminal-http", RequirePermission(PermSettingsView, http.HandlerFunc(s.handleGetTerminalHTTP))},
		{"PUT /api/settings/terminal-http", RequirePermission(PermUsersManage, s.RequireStepUp(RequireJSON(http.HandlerFunc(s.handlePutTerminalHTTP))))},
	}
}

func (s *Service) handleGetTerminalHTTP(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"terminal_over_http": s.TerminalOverHTTP()})
}

func (s *Service) handlePutTerminalHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On *bool `json:"terminal_over_http"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.On == nil {
		s.fail(w, inputErr("terminal_over_http_missing", "terminal_over_http must be true or false"))
		return
	}
	by, _ := UserFrom(r.Context())
	if err := s.SetTerminalOverHTTP(r.Context(), by, *req.On); err != nil {
		s.fail(w, err)
		return
	}
	s.handleGetTerminalHTTP(w, r)
}
