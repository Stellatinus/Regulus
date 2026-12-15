package auth

import (
	"errors"
	"net/http"
)

// twoFactorPath is the prefix of the endpoints a user who must still set up
// two-factor authentication may use.
const twoFactorPath = "/api/account/two-factor"

// twoFactorRoutes are the endpoints about two-factor authentication:
//
//	GET    /api/account/two-factor                 the own state
//	POST   /api/account/two-factor/setup           start the setup (password): secret and QR code
//	POST   /api/account/two-factor/enable          confirm with a code: turns it on, returns the recovery codes
//	POST   /api/account/two-factor/disable         turn it off (password and code)
//	POST   /api/account/two-factor/recovery-codes  make new recovery codes (password and code)
//	DELETE /api/users/{username}/two-factor        remove the second factor of a user
//	GET    /api/settings/security                  who must use two-factor
//	PUT    /api/settings/security                  change that
func twoFactorRoutes(s *Service) []Route {
	admin := func(h http.HandlerFunc) http.Handler { return RequirePermission(PermUsersManage, h) }
	adminJSON := func(h http.HandlerFunc) http.Handler {
		return RequirePermission(PermUsersManage, s.RequireStepUp(RequireJSON(h)))
	}
	return []Route{
		{"GET " + twoFactorPath, http.HandlerFunc(s.handleTwoFactorStatus)},
		{"POST " + twoFactorPath + "/setup", RequireJSON(http.HandlerFunc(s.handleTwoFactorSetup))},
		{"POST " + twoFactorPath + "/enable", RequireJSON(http.HandlerFunc(s.handleTwoFactorEnable))},
		{"POST " + twoFactorPath + "/disable", RequireJSON(http.HandlerFunc(s.handleTwoFactorDisable))},
		{"POST " + twoFactorPath + "/recovery-codes", RequireJSON(http.HandlerFunc(s.handleRecoveryCodes))},
		{"DELETE /api/users/{username}/two-factor", adminJSON(s.handleResetTwoFactor)},
		{"GET /api/settings/security", admin(s.handleGetSecurity)},
		{"PUT /api/settings/security", adminJSON(s.handlePutSecurity)},
	}
}

func (s *Service) handleTwoFactorStatus(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	st, err := s.TwoFactorStatus(r.Context(), user)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Service) handleTwoFactorSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	user, _ := UserFrom(r.Context())
	setup, err := s.BeginTwoFactor(r.Context(), user, req.Password)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, setup)
}

func (s *Service) handleTwoFactorEnable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	user, _ := UserFrom(r.Context())
	codes, err := s.EnableTwoFactor(r.Context(), user, req.Code)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

func (s *Service) handleTwoFactorDisable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	user, _ := UserFrom(r.Context())
	if err := s.DisableTwoFactor(r.Context(), user, req.Password, req.Code); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	user, _ := UserFrom(r.Context())
	codes, err := s.RenewRecoveryCodes(r.Context(), user, req.Password, req.Code)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

func (s *Service) handleResetTwoFactor(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !readJSON(w, r, &req) {
		return
	}
	by, _ := UserFrom(r.Context())
	if err := s.ResetTwoFactor(r.Context(), by, r.PathValue("username")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleGetSecurity(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"two_factor_policy":    s.Policy(),
		"two_factor_roles":     s.TwoFactorRoles(),
		"two_factor_available": s.box != nil,
		"passkey_policy":       s.PasskeyPolicy(),
		"passkeys_available":   s.PasskeysAvailable(),
		"step_up_max_seconds":  s.StepUpMaxSeconds(),
	})
}

func (s *Service) handlePutSecurity(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Policy           *Policy        `json:"two_factor_policy"`
		Roles            *[]string      `json:"two_factor_roles"`
		PasskeyPolicy    *PasskeyPolicy `json:"passkey_policy"`
		StepUpMaxSeconds *int           `json:"step_up_max_seconds"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Policy == nil && req.Roles == nil && req.PasskeyPolicy == nil && req.StepUpMaxSeconds == nil {
		s.fail(w, inputErr("policy_invalid", "at least one security setting is required"))
		return
	}
	by, _ := UserFrom(r.Context())
	if req.Roles != nil {
		if req.Policy != nil && *req.Policy != PolicyRoles && *req.Policy != PolicyOff {
			s.fail(w, inputErr("policy_invalid", `two_factor_roles can only be set with two_factor_policy "roles" or omitted`))
			return
		}
		if len(*req.Roles) > 0 && s.box == nil {
			s.fail(w, ErrTwoFactorUnavailable)
			return
		}
		if err := s.SetPolicyRoles(r.Context(), by, *req.Roles); err != nil {
			s.fail(w, err)
			return
		}
	} else if req.Policy != nil {
		if *req.Policy == PolicyRoles {
			s.fail(w, inputErr("policy_invalid", `two_factor_policy "roles" requires two_factor_roles`))
			return
		}
		if *req.Policy != PolicyOff && s.box == nil {
			s.fail(w, ErrTwoFactorUnavailable)
			return
		}
		if err := s.SetPolicy(r.Context(), by, *req.Policy); err != nil {
			s.fail(w, err)
			return
		}
	}
	if req.PasskeyPolicy != nil {
		if err := s.SetPasskeyPolicy(r.Context(), by, *req.PasskeyPolicy); err != nil {
			s.fail(w, err)
			return
		}
	}
	if req.StepUpMaxSeconds != nil {
		if err := s.SetStepUpMaxSeconds(r.Context(), by, *req.StepUpMaxSeconds); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.handleGetSecurity(w, r)
}

// failTwoFactor maps the errors of this file; it reports whether it did.
func (s *Service) failTwoFactor(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, ErrInvalidCode):
		writeFail(w, http.StatusForbidden, err)
	case errors.Is(err, ErrTwoFactorOn), errors.Is(err, ErrTwoFactorOff), errors.Is(err, ErrTwoFactorNotStarted), errors.Is(err, ErrTwoFactorMandatory):
		writeFail(w, http.StatusConflict, err)
	case errors.Is(err, ErrTwoFactorUnavailable):
		writeFail(w, http.StatusServiceUnavailable, err)
	default:
		return false
	}
	return true
}
