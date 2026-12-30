package auth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// maxPasskeyBody bounds the answer of an authenticator: an attestation object
// with a certificate chain can be a few kilobytes, and the JSON around it adds
// more. It is bigger than the 4 KiB of the other endpoints.
const maxPasskeyBody = 64 << 10

// passkeyRoutes are the endpoints about passkeys:
//
//	GET    /api/account/passkeys           the own state and the passkeys
//	POST   /api/account/passkeys/options   start adding one (recent password)
//	POST   /api/account/passkeys           finish adding one (recent password)
//	DELETE /api/account/passkeys/{id}      remove one (recent password)
//
// The two sign-in endpoints are public and are added by Register:
// POST /api/auth/passkey/options and POST /api/auth/passkey/login.
func passkeyRoutes(s *Service) []Route {
	stepUp := func(h http.HandlerFunc) http.Handler {
		return s.RequireStepUp(RequireJSON(h))
	}
	return []Route{
		{"GET /api/account/passkeys", http.HandlerFunc(s.handlePasskeyStatus)},
		{"POST /api/account/passkeys/options", stepUp(s.handleBeginPasskeyRegistration)},
		{"POST /api/account/passkeys", stepUp(s.handleFinishPasskeyRegistration)},
		{"DELETE /api/account/passkeys/{id}", stepUp(s.handleRemovePasskey)},
	}
}

func (s *Service) handlePasskeyStatus(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	st, err := s.PasskeyStatus(r.Context(), user)
	if err != nil {
		s.fail(w, err)
		return
	}
	st.Available = st.Available && s.passkeysAvailableFor(r)
	writeJSON(w, http.StatusOK, st)
}

func (s *Service) handleBeginPasskeyRegistration(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !readJSON(w, r, &req) {
		return
	}
	user, _ := UserFrom(r.Context())
	creation, err := s.BeginPasskeyRegistration(r.Context(), user)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, creation)
}

func (s *Service) handleFinishPasskeyRegistration(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ceremony   string          `json:"ceremony"`
		Name       string          `json:"name"`
		Credential json.RawMessage `json:"credential"`
	}
	if !readJSONLimit(w, r, &req) {
		return
	}
	user, _ := UserFrom(r.Context())
	p, err := s.FinishPasskeyRegistration(r.Context(), user, req.Ceremony, req.Name, req.Credential)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Service) handleRemovePasskey(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !readJSON(w, r, &req) {
		return
	}
	user, _ := UserFrom(r.Context())
	if err := s.RemovePasskey(r.Context(), user, r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleBeginPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !readJSON(w, r, &req) {
		return
	}
	assertion, err := s.BeginPasskeyLogin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, assertion)
}

func (s *Service) handleFinishPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ceremony   string          `json:"ceremony"`
		Credential json.RawMessage `json:"credential"`
	}
	if !readJSONLimit(w, r, &req) {
		return
	}
	res, err := s.FinishPasskeyLogin(s.withRequestClient(r), s.remoteIP(r), req.Ceremony, req.Credential)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.RecordBrowserTimezone(r.Context(), res.User.ID, r.Header.Get("X-Regulus-Timezone"))
	s.setSessionCookie(w, r, res.Token, res.Expires)
	writeJSON(w, http.StatusOK, res.User)
}

// readJSONLimit is readJSON with a bigger body (an authenticator's answer).
func readJSONLimit(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPasskeyBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			writeErrorCode(w, http.StatusBadRequest, "invalid JSON body", codeInvalidJSON)
			return false
		}
		writeErrorCode(w, http.StatusBadRequest, "invalid JSON body", codeInvalidJSON)
		return false
	}
	return true
}

// failPasskey maps the errors of this file; it reports whether it did.
func (s *Service) failPasskey(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, ErrPasskeyUnavailable), errors.Is(err, ErrLastPasskey):
		writeFail(w, http.StatusConflict, err)
	case errors.Is(err, ErrPasskeyRequired), errors.Is(err, ErrPasskeyClone):
		writeFail(w, http.StatusForbidden, err)
	case errors.Is(err, ErrPasskeyNotFound):
		writeFail(w, http.StatusNotFound, err)
	case errors.Is(err, ErrPasskeyCeremony), errors.Is(err, ErrPasskeyVerification):
		writeFail(w, http.StatusBadRequest, err)
	case errors.Is(err, ErrPasskeyFailed):
		writeFail(w, http.StatusUnauthorized, err)
	default:
		return false
	}
	return true
}
