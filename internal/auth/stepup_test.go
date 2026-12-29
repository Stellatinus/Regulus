package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// stepUpRoutes are the account endpoints that need a recent proof of the
// password (docs/authentication.md), with a body each would accept.
var stepUpRoutes = []struct {
	method, path string
	body         any
}{
	{"POST", "/api/users", map[string]string{"username": "newbie", "password": otherPassword, "role": "viewer"}},
	{"PATCH", "/api/users/gina", map[string]any{"role": "operator"}},
	{"POST", "/api/users/gina/reset", struct{}{}},
	{"PATCH", "/api/users/gina/profile", map[string]any{"first_name": "Gina"}},
	{"DELETE", "/api/users/gina/picture", struct{}{}},
	{"DELETE", "/api/users/gina/two-factor", struct{}{}},
	{"DELETE", "/api/users/gina", struct{}{}},
	{"PUT", "/api/settings/security", map[string]any{"two_factor_policy": "admins"}},
	{"PUT", "/api/settings/terminal-http", map[string]any{"terminal_over_http": true}},
	{"POST", "/api/roles", map[string]any{"name": "helpdesk", "permissions": []string{"servers.read"}}},
	{"PATCH", "/api/roles/helpdesk", map[string]any{"description": "x"}},
	{"DELETE", "/api/roles/helpdesk", struct{}{}},
}

// clockAt makes the service's clock settable.
func clockAt(s *Service) *time.Time {
	now := time.Now()
	s.now = func() time.Time { return now }
	return &now
}

func codeOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return body.Code
}

func TestStepUpIsAskedForOnceTheLoginIsOld(t *testing.T) {
	t.Parallel()
	s := newService(t)
	now := clockAt(s)
	admin, _ := setup(t, s)
	addUser(t, s, admin, "gina", RoleViewer)
	c := newClient(t, s)
	loginAs(t, c, "admin", goodPassword)

	// A login is a proof: right after it nothing is asked.
	if rec := c.do("PATCH", "/api/users/gina", map[string]any{"role": "operator"}); rec.Code != http.StatusOK {
		t.Fatalf("right after the login: status = %d, body = %s", rec.Code, rec.Body)
	}

	*now = now.Add(StepUpWindow + time.Second)
	for _, r := range stepUpRoutes {
		rec := c.do(r.method, r.path, r.body)
		if rec.Code != http.StatusForbidden || codeOf(t, rec) != ReauthRequiredCode {
			t.Errorf("%s %s without a recent proof: status = %d, body = %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	// Reading and the own account are not affected.
	if rec := c.do("GET", "/api/users", nil); rec.Code != http.StatusOK {
		t.Errorf("list users: status = %d", rec.Code)
	}
	if rec := c.do("GET", "/api/account/sessions", nil); rec.Code != http.StatusOK {
		t.Errorf("own sessions: status = %d", rec.Code)
	}

	if rec := c.do("POST", "/api/account/reauth", map[string]string{"password": "wrong password!"}); rec.Code != http.StatusForbidden || codeOf(t, rec) != "wrong_password" {
		t.Errorf("wrong password: status = %d, body = %s", rec.Code, rec.Body)
	}
	rec := c.do("POST", "/api/account/reauth", map[string]string{"password": goodPassword})
	if rec.Code != http.StatusOK {
		t.Fatalf("reauth: status = %d, body = %s", rec.Code, rec.Body)
	}
	var got struct {
		Until time.Time `json:"reauth_until"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Until.Sub(now.Add(StepUpWindow)).Abs() > time.Second {
		t.Errorf("reauth_until = %v, want %v (%v)", got.Until, now.Add(StepUpWindow), err)
	}
	if rec := c.do("POST", "/api/users", stepUpRoutes[0].body); rec.Code != http.StatusCreated {
		t.Errorf("after the proof: status = %d, body = %s", rec.Code, rec.Body)
	}

	// The proof belongs to the session, not to the user.
	other := newClient(t, s)
	other.handler = c.handler
	loginAs(t, other, "admin", goodPassword)
	*now = now.Add(StepUpWindow + time.Second)
	if rec := other.do("PATCH", "/api/users/gina", map[string]any{"role": "viewer"}); codeOf(t, rec) != ReauthRequiredCode {
		t.Errorf("an old second session: status = %d", rec.Code)
	}

	entries, err := s.Audit(context.Background(), 50)
	if err != nil || !hasEvent(entries, EventReauth, "admin", "admin") {
		t.Errorf("the re-authentication is not in the audit log: %v", err)
	}
}

func TestStepUpComesAfterThePermission(t *testing.T) {
	t.Parallel()
	s := newService(t)
	now := clockAt(s)
	admin, _ := setup(t, s)
	addUser(t, s, admin, "viewer1", RoleViewer)
	c := newClient(t, s)
	loginAs(t, c, "viewer1", otherPassword)
	*now = now.Add(StepUpWindow + time.Second)
	rec := c.do("POST", "/api/users", stepUpRoutes[0].body)
	if rec.Code != http.StatusForbidden || codeOf(t, rec) == ReauthRequiredCode {
		t.Errorf("a viewer is asked for the password instead of refused: %d %s", rec.Code, rec.Body)
	}
}

func TestStepUpNeedsTheCodeWithTwoFactor(t *testing.T) {
	t.Parallel()
	s := newService(t)
	now := clockAt(s)
	e := enroll(t, s)
	c := newClient(t, s)
	c.cookie = &http.Cookie{Name: CookieName, Value: e.session}
	*now = now.Add(StepUpWindow + time.Second)

	if rec := c.do("POST", "/api/account/reauth", map[string]string{"password": goodPassword}); rec.Code != http.StatusForbidden || codeOf(t, rec) != CodeRequiredCode {
		t.Errorf("password without a code: status = %d, body = %s", rec.Code, rec.Body)
	}
	if rec := c.do("PUT", "/api/settings/security", map[string]any{"two_factor_policy": "off"}); codeOf(t, rec) != ReauthRequiredCode {
		t.Errorf("a failed proof counted: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do("POST", "/api/account/reauth", map[string]string{"password": "wrong password!", "code": e.code(s)}); rec.Code != http.StatusForbidden {
		t.Errorf("wrong password with a good code: status = %d", rec.Code)
	}
	if rec := c.do("POST", "/api/account/reauth", map[string]string{"password": goodPassword, "code": e.code(s)}); rec.Code != http.StatusOK {
		t.Fatalf("password and code: status = %d, body = %s", rec.Code, rec.Body)
	}
	if rec := c.do("PUT", "/api/settings/security", map[string]any{"two_factor_policy": "off"}); rec.Code != http.StatusOK {
		t.Errorf("after the proof: status = %d, body = %s", rec.Code, rec.Body)
	}

	// A recovery code works too, and is used up.
	*now = now.Add(StepUpWindow + time.Second)
	if rec := c.do("POST", "/api/account/reauth", map[string]string{"password": goodPassword, "code": e.recovery[0]}); rec.Code != http.StatusOK {
		t.Errorf("recovery code: status = %d", rec.Code)
	}
	*now = now.Add(StepUpWindow + time.Second)
	if rec := c.do("POST", "/api/account/reauth", map[string]string{"password": goodPassword, "code": e.recovery[0]}); rec.Code != http.StatusForbidden {
		t.Errorf("a recovery code worked twice: status = %d", rec.Code)
	}
}

func TestReauthenticateIsRateLimited(t *testing.T) {
	t.Parallel()
	s := newService(t)
	u, token := setup(t, s)
	ctx := context.Background()
	for range maxFailures {
		if _, err := s.Reauthenticate(ctx, u, hashToken(token), "wrong password!", ""); !errors.Is(err, ErrWrongPassword) {
			t.Fatalf("wrong password: %v", err)
		}
	}
	if _, err := s.Reauthenticate(ctx, u, hashToken(token), goodPassword, ""); !errors.Is(err, ErrRateLimited) {
		t.Errorf("after %d failures: %v, want ErrRateLimited", maxFailures, err)
	}
}

func TestStepUpConfigurableWindowAndCap(t *testing.T) {
	t.Parallel()
	s := newService(t)
	now := clockAt(s)
	setup(t, s)
	c := newClient(t, s)
	loginAs(t, c, "admin", goodPassword)

	// Default is 5 minutes (300s).
	if got := s.StepUpMaxSeconds(); got != 300 {
		t.Fatalf("default StepUpMaxSeconds = %d, want 300", got)
	}

	// Out-of-bounds values are rejected.
	for _, bad := range []int{-1, 30, 59, 43201} {
		if rec := c.do("PUT", "/api/settings/security", map[string]any{"step_up_max_seconds": bad}); rec.Code != http.StatusBadRequest {
			t.Errorf("step_up_max_seconds=%d: status = %d, want 400", bad, rec.Code)
		}
	}

	// Admin raises the maximum to 1 hour.
	if rec := c.do("PUT", "/api/settings/security", map[string]any{"step_up_max_seconds": 3600}); rec.Code != http.StatusOK {
		t.Fatalf("set 3600: %d %s", rec.Code, rec.Body)
	}

	// GET /api/auth/me exposes step_up_max_seconds for the StepUp dialog.
	meRec := c.do("GET", "/api/auth/me", nil)
	var me struct {
		StepUpMaxSeconds *int `json:"step_up_max_seconds"`
	}
	if err := json.Unmarshal(meRec.Body.Bytes(), &me); err != nil || me.StepUpMaxSeconds == nil || *me.StepUpMaxSeconds != 3600 {
		t.Fatalf("/api/auth/me step_up_max_seconds = %v, want 3600 (%v)", me.StepUpMaxSeconds, err)
	}

	// Negative duration_seconds is rejected.
	if rec := c.do("POST", "/api/account/reauth", map[string]any{"password": goodPassword, "duration_seconds": -5}); rec.Code != http.StatusBadRequest {
		t.Errorf("negative duration_seconds: status = %d, want 400", rec.Code)
	}

	// User chooses 30 minutes: stays confirmed at 25m, expires at 30m + 1s.
	rec := c.do("POST", "/api/account/reauth", map[string]any{"password": goodPassword, "duration_seconds": 1800})
	if rec.Code != http.StatusOK {
		t.Fatalf("reauth 30m: %d %s", rec.Code, rec.Body)
	}
	*now = now.Add(25 * time.Minute)
	if r := c.do("PUT", "/api/settings/security", map[string]any{"step_up_max_seconds": 3600}); r.Code != http.StatusOK {
		t.Errorf("still within 30m: %d %s", r.Code, r.Body)
	}
	*now = now.Add(5*time.Minute + time.Second)
	if r := c.do("PUT", "/api/settings/security", map[string]any{"step_up_max_seconds": 3600}); r.Code != http.StatusForbidden {
		t.Errorf("past 30m: status = %d, want 403", r.Code)
	}

	// User requests 2 hours (above 1h cap) -> capped to 1 hour.
	rec = c.do("POST", "/api/account/reauth", map[string]any{"password": goodPassword, "duration_seconds": 7200})
	if rec.Code != http.StatusOK {
		t.Fatalf("reauth 2h: %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Until time.Time `json:"reauth_until"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Until.Sub(now.Add(time.Hour)).Abs() > time.Second {
		t.Errorf("capped reauth_until = %v, want %v", got.Until, now.Add(time.Hour))
	}

	// Lowering the admin ceiling immediately caps the active proof.
	if r := c.do("PUT", "/api/settings/security", map[string]any{"step_up_max_seconds": 300}); r.Code != http.StatusOK {
		t.Fatalf("lower to 300: %d %s", r.Code, r.Body)
	}
	*now = now.Add(6 * time.Minute)
	if r := c.do("PUT", "/api/settings/security", map[string]any{"step_up_max_seconds": 300}); r.Code != http.StatusForbidden {
		t.Errorf("after lowering ceiling: status = %d, want 403", r.Code)
	}

	// Admin allows until sign-out (0); user confirms until_logout -> lasts 24h.
	if r := c.do("POST", "/api/account/reauth", map[string]any{"password": goodPassword}); r.Code != http.StatusOK {
		t.Fatalf("reauth: %d", r.Code)
	}
	if r := c.do("PUT", "/api/settings/security", map[string]any{"step_up_max_seconds": 0}); r.Code != http.StatusOK {
		t.Fatalf("set 0: %d %s", r.Code, r.Body)
	}
	if r := c.do("POST", "/api/account/reauth", map[string]any{"password": goodPassword, "until_logout": true}); r.Code != http.StatusOK {
		t.Fatalf("reauth until_logout: %d %s", r.Code, r.Body)
	}
	*now = now.Add(24 * time.Hour)
	if r := c.do("PUT", "/api/settings/security", map[string]any{"step_up_max_seconds": 0}); r.Code != http.StatusOK {
		t.Errorf("until_logout after 24h: %d %s", r.Code, r.Body)
	}
}

func TestTwoFactorPolicyRoles(t *testing.T) {
	t.Parallel()
	s := newService(t)
	admin, _ := setup(t, s)
	c := newClient(t, s)
	loginAs(t, c, "admin", goodPassword)
	ctx := context.Background()

	// Create a custom role and users in different roles.
	if _, err := s.CreateRole(ctx, admin, "deployer", "Deploys apps", []string{PermServersRead}); err != nil {
		t.Fatal(err)
	}
	op, err := s.CreateUser(ctx, admin, "op1", goodPassword, RoleOperator)
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := s.CreateUser(ctx, admin, "view1", goodPassword, RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	dep, err := s.CreateUser(ctx, admin, "dep1", goodPassword, Role("deployer"))
	if err != nil {
		t.Fatal(err)
	}

	// Unknown role is rejected.
	if rec := c.do("PUT", "/api/settings/security", map[string]any{"two_factor_roles": []string{"admin", "ghost"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown role: status = %d, want 400", rec.Code)
	}

	// Require 2FA for operator and custom role deployer (not viewer or admin).
	rec := c.do("PUT", "/api/settings/security", map[string]any{"two_factor_roles": []string{"operator", "deployer"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("set roles: %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Policy Policy   `json:"two_factor_policy"`
		Roles  []string `json:"two_factor_roles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Policy != PolicyRoles || len(got.Roles) != 2 || got.Roles[0] != "deployer" || got.Roles[1] != "operator" {
		t.Fatalf("got policy=%q roles=%v, want roles [deployer operator]", got.Policy, got.Roles)
	}
	if !s.Mandatory(ctx, op) || !s.Mandatory(ctx, dep) {
		t.Errorf("expected operator and deployer to be mandatory")
	}
	if s.Mandatory(ctx, viewer) || s.Mandatory(ctx, admin) {
		t.Errorf("expected viewer and admin NOT to be mandatory")
	}

	// Empty roles turns the requirement off.
	rec = c.do("PUT", "/api/settings/security", map[string]any{"two_factor_roles": []string{}})
	if rec.Code != http.StatusOK {
		t.Fatalf("clear roles: %d %s", rec.Code, rec.Body)
	}
	if s.Policy() != PolicyOff || s.Mandatory(ctx, op) {
		t.Errorf("after clearing roles: policy=%q mandatory(op)=%v", s.Policy(), s.Mandatory(ctx, op))
	}
}
