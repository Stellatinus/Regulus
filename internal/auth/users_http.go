package auth

import (
	"errors"
	"net/http"
	"strconv"
)

// Route is an API endpoint that needs a login.
type Route struct {
	Pattern string
	Handler http.Handler
}

// RequirePermission lets a request through only if the logged-in user has the
// permission, otherwise it answers 403. Use it inside Service.Require.
func RequirePermission(permission string, next http.Handler) http.Handler {
	return RequireAnyPermission([]string{permission}, next)
}

// RequireAnyPermission lets a request through if the user has at least one of
// the permissions.
func RequireAnyPermission(permissions []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, ok := UserFrom(r.Context()); ok {
			for _, p := range permissions {
				if u.Can(p) {
					next.ServeHTTP(w, r)
					return
				}
			}
		}
		writeFail(w, http.StatusForbidden, ErrForbidden)
	})
}

// APIRoutes are the account endpoints. They all need a login (wrap them with
// Require) and check a permission: users.manage for the accounts,
// roles.manage for the roles, audit.read for the audit log. The ones under
// /api/account are for the logged-in user's own account.
//
//	GET    /api/users                  list the accounts
//	POST   /api/users                  create an account
//	PATCH  /api/users/{username}       change role or enable/disable
//	DELETE /api/users/{username}       delete an account
//	POST   /api/users/{username}/reset make a one-time password reset token
//	GET    /api/audit                  account events (filters: actor, group, q, before, limit)
//	GET    /api/roles                  the roles and the permissions (users.manage or roles.manage)
//	POST   /api/roles                  create a role
//	PATCH  /api/roles/{name}           change a custom role
//	DELETE /api/roles/{name}           delete a custom role
//	POST   /api/account/password       change the own password
//	GET    /api/account/sessions       list the own sessions
//	DELETE /api/account/sessions/{id}  end one of the own sessions
//	POST   /api/account/reauth         prove the password (and code) again, for StepUpWindow
//
// The profile (names, email, picture) has its own list at profileRoutes.
//
// The changes to accounts and roles also need a recent proof of the password
// (RequireStepUp); the list is in docs/authentication.md.
//
// The two-factor endpoints are listed at twoFactorRoutes.
//
// The Service may be nil to list the routes only.
func APIRoutes(s *Service) []Route {
	users := func(h http.HandlerFunc) http.Handler { return RequirePermission(PermUsersManage, h) }
	// Every change to accounts and roles needs a recent proof of the password
	// (stepup.go), checked after the permission.
	usersJSON := func(h http.HandlerFunc) http.Handler {
		return RequirePermission(PermUsersManage, s.RequireStepUp(RequireJSON(h)))
	}
	rolesJSON := func(h http.HandlerFunc) http.Handler {
		return RequirePermission(PermRolesManage, s.RequireStepUp(RequireJSON(h)))
	}
	routes := []Route{
		{"GET /api/users", users(s.handleListUsers)},
		{"POST /api/users", usersJSON(s.handleCreateUser)},
		{"PATCH /api/users/{username}", usersJSON(s.handleUpdateUser)},
		{"DELETE /api/users/{username}", usersJSON(s.handleDeleteUser)},
		{"POST /api/users/{username}/reset", usersJSON(s.handleCreateReset)},
		{"GET /api/audit", RequirePermission(PermAuditRead, http.HandlerFunc(s.handleAudit))},
		{"GET /api/roles", RequireAnyPermission([]string{PermUsersManage, PermRolesManage}, http.HandlerFunc(s.handleListRoles))},
		{"POST /api/roles", rolesJSON(s.handleCreateRole)},
		{"PATCH /api/roles/{name}", rolesJSON(s.handleUpdateRole)},
		{"DELETE /api/roles/{name}", rolesJSON(s.handleDeleteRole)},
		{"POST /api/account/password", RequireJSON(http.HandlerFunc(s.handleChangePassword))},
		{"GET /api/account/sessions", http.HandlerFunc(s.handleListSessions)},
		{"DELETE /api/account/sessions/{id}", RequireJSON(http.HandlerFunc(s.handleRevokeSession))},
		{"POST /api/account/reauth", RequireJSON(http.HandlerFunc(s.handleReauth))},
	}
	routes = append(routes, profileRoutes(s)...)
	routes = append(routes, tokenRoutes(s)...)
	routes = append(routes, twoFactorRoutes(s)...)
	routes = append(routes, passkeyRoutes(s)...)
	return append(routes, hubSecurityRoutes(s)...)
}

func (s *Service) fail(w http.ResponseWriter, err error) {
	if s.failTwoFactor(w, err) {
		return
	}
	if s.failPasskey(w, err) {
		return
	}
	switch {
	case isInputError(err):
		writeFail(w, http.StatusBadRequest, err)
	case errors.Is(err, ErrUserNotFound), errors.Is(err, ErrSessionNotFound), errors.Is(err, ErrRoleNotFound), errors.Is(err, ErrTokenNotFound):
		writeFail(w, http.StatusNotFound, err)
	case errors.Is(err, ErrUserExists), errors.Is(err, ErrLastAdmin), errors.Is(err, ErrRoleExists), errors.Is(err, ErrBuiltinRole), errors.Is(err, ErrRoleInUse):
		writeFail(w, http.StatusConflict, err)
	case errors.Is(err, ErrInvalidReset):
		writeFail(w, http.StatusBadRequest, err)
	case errors.Is(err, ErrUnauthenticated):
		writeFail(w, http.StatusUnauthorized, err)
	case errors.Is(err, ErrWrongPassword), errors.Is(err, ErrForbidden):
		writeFail(w, http.StatusForbidden, err)
	case errors.Is(err, ErrRateLimited):
		w.Header().Set("Retry-After", "900")
		writeFail(w, http.StatusTooManyRequests, err)
	case errors.Is(err, ErrBusy):
		w.Header().Set("Retry-After", "5")
		writeFail(w, http.StatusServiceUnavailable, err)
	default:
		s.log.Error("request failed", "err", err)
		writeErrorCode(w, http.StatusInternalServerError, "internal error", codeInternal)
	}
}

func (s *Service) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.UsersWithProfiles(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Service) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     Role   `json:"role"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	by, _ := UserFrom(r.Context())
	u, err := s.CreateUser(r.Context(), by, req.Username, req.Password, req.Role)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Service) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role     *Role `json:"role"`
		Disabled *bool `json:"disabled"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	by, _ := UserFrom(r.Context())
	u, err := s.UpdateUser(r.Context(), by, r.PathValue("username"), UserChange{Role: req.Role, Disabled: req.Disabled})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Service) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !readJSON(w, r, &req) {
		return
	}
	by, _ := UserFrom(r.Context())
	if err := s.DeleteUser(r.Context(), by, r.PathValue("username")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleCreateReset(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !readJSON(w, r, &req) {
		return
	}
	by, _ := UserFrom(r.Context())
	username := r.PathValue("username")
	token, expires, err := s.CreateReset(r.Context(), by, username)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{
		"username":   normalizeUsername(username),
		"token":      token,
		"expires_at": expires,
	})
}

func (s *Service) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"new_password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.ResetPassword(s.withRequestClient(r), s.remoteIP(r), req.Token, req.Password); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleAudit(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeErrorCode(w, http.StatusBadRequest, "limit must be a positive number", codeInvalidLimit)
			return
		}
		limit = n
	}
	q := r.URL.Query()
	f := AuditFilter{Actor: q.Get("actor"), Group: q.Get("group"), Query: q.Get("q"), Events: q["event"]}
	if len(f.Events) > maxAuditEvents {
		writeErrorCode(w, http.StatusBadRequest, "too many event names", codeInvalidEvent)
		return
	}
	for _, e := range f.Events {
		if !validAuditEventName(e) {
			writeErrorCode(w, http.StatusBadRequest, "event is not an event name", codeInvalidEvent)
			return
		}
	}
	if f.Group != "" && !ValidAuditGroup(f.Group) {
		writeErrorCode(w, http.StatusBadRequest, "group is not one of security, nodes, accounts, plugins, other", codeInvalidGroup)
		return
	}
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			writeErrorCode(w, http.StatusBadRequest, "before must be an entry id", codeInvalidBefore)
			return
		}
		f.Before = n
	}
	entries, err := s.AuditFiltered(r.Context(), f, limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

// maxAuditEvents bounds the event names one request may list: the dashboard
// sends the events whose text matches what was typed, and there are fewer than
// a hundred events.
const maxAuditEvents = 200

// validAuditEventName accepts what an event name looks like: lower-case
// letters, digits and underscores, at most 64 characters (#654).
func validAuditEventName(e string) bool {
	if e == "" || len(e) > 64 {
		return false
	}
	for _, r := range e {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Service) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	user, _ := UserFrom(r.Context())
	if err := s.ChangePassword(r.Context(), user, sessionToken(r), req.Current, req.New); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleListSessions(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	list, err := s.Sessions(r.Context(), user, sessionToken(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Service) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !readJSON(w, r, &req) {
		return
	}
	user, _ := UserFrom(r.Context())
	if err := s.RevokeSession(r.Context(), user, r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
