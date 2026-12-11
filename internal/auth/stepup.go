package auth

// stepup.go: step-up re-authentication (#279). The actions that would turn a
// stolen session into lasting control (a new admin, a changed role or
// permission, an enrollment token, an update installed as root...) need a
// recent proof of the password, and of the second factor when the user has
// one. The proof is kept on the session for StepUpWindow; a login counts as
// one. Which routes need it is decided where they are registered: here for
// the accounts, in package hub for the fleet and the updates.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// StepUpWindow is the default duration a proof of the password (and second
// factor) lets a session do the actions that need one, kept as the default
// when an administrator has not configured a different maximum (#702).
const StepUpWindow = 5 * time.Minute

// Bounds of the administrator-configured step-up maximum window (#702).
// A stored value of 0 means "until sign-out" (capped by the session's expiry).
const (
	StepUpMinWindow = 1 * time.Minute
	StepUpMaxLimit  = 12 * time.Hour

	stepUpMaxSetting = "step_up_max_seconds"
)

// ReauthRequiredCode is the code of the 403 answer to a request that needs a
// recent proof: the dashboard asks for the password (and code) and retries.
const ReauthRequiredCode = "reauth_required"

// CodeRequiredCode is the code of the 403 answer to a re-authentication
// without a code by a user who has two-factor on: the dashboard then asks for
// one. Nothing is checked or counted for such a request.
const CodeRequiredCode = "two_factor_code_required"

// Audit events of step-up re-authentication.
const (
	// EventReauth is the audit event of a successful re-authentication. A wrong
	// password is recorded as EventPasswordFailed with the detail
	// "re-authentication".
	EventReauth = "reauthenticated"
	// EventStepUpWindowChange is recorded when an admin changes the maximum
	// step-up confirmation window.
	EventStepUpWindowChange = "step_up_window_changed"
)

// ErrReauthRequired is the answer to a sensitive action without a recent proof.
var ErrReauthRequired = errors.New("confirm your password to do this")

// sessionKey carries the session of an authenticated request.
type sessionKey struct{}

// session is what Require learns about the session of a request.
type session struct {
	tokenHash   string
	expiresAt   time.Time
	reauthAt    time.Time // zero: never proved since this column existed
	reauthUntil time.Time // zero: legacy session before migration 0032 (reauthAt + StepUpWindow)
}

func sessionFrom(ctx context.Context) (session, bool) {
	s, ok := ctx.Value(sessionKey{}).(session)
	return s, ok
}

// StepUpMaxSeconds returns the administrator-configured maximum duration (in
// seconds) a step-up confirmation may last. 0 means "until sign-out".
func (s *Service) StepUpMaxSeconds() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stepUpMaxSeconds
}

// SetStepUpMaxSeconds sets the maximum step-up confirmation duration in
// seconds (60..43200, or 0 for "until sign-out").
func (s *Service) SetStepUpMaxSeconds(ctx context.Context, by User, seconds int) error {
	minSecs := int(StepUpMinWindow.Seconds())
	maxSecs := int(StepUpMaxLimit.Seconds())
	if seconds != 0 && (seconds < minSecs || seconds > maxSecs) {
		return inputErr("step_up_window_invalid", fmt.Sprintf("step_up_max_seconds must be 0 (until sign-out) or between %d and %d", minSecs, maxSecs))
	}
	if err := s.store.putSetting(ctx, stepUpMaxSetting, strconv.Itoa(seconds)); err != nil {
		return err
	}
	s.mu.Lock()
	s.stepUpMaxSeconds = seconds
	s.mu.Unlock()
	detail := "until_logout"
	if seconds > 0 {
		detail = (time.Duration(seconds) * time.Second).String()
	}
	s.audit(ctx, by.Username, EventStepUpWindowChange, "", detail)
	return nil
}

func (s *Service) loadStepUpMax(ctx context.Context) error {
	v, ok, err := s.store.setting(ctx, stepUpMaxSetting)
	if err != nil {
		return fmt.Errorf("read step-up window: %w", err)
	}
	s.stepUpMaxSeconds = int(StepUpWindow.Seconds())
	if ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err == nil && (n == 0 || (n >= int(StepUpMinWindow.Seconds()) && n <= int(StepUpMaxLimit.Seconds()))) {
			s.stepUpMaxSeconds = n
		}
	}
	return nil
}

// initialReauthUntil returns the step-up expiry for a freshly created session.
// When the admin has not changed the default (5 minutes), it matches the
// previous behaviour of StepUpWindow.
func (s *Service) initialReauthUntil(now, expires time.Time) time.Time {
	maxSecs := s.StepUpMaxSeconds()
	if maxSecs == 0 {
		return expires
	}
	until := now.Add(time.Duration(maxSecs) * time.Second)
	if until.After(expires) {
		return expires
	}
	return until
}

// recent reports whether the session holds a valid step-up proof right now.
func (s *Service) recent(sess session) bool {
	if sess.reauthAt.IsZero() {
		return false
	}
	now := s.now()
	if now.Sub(sess.reauthAt) < -time.Minute { // a little clock skew between hubs is fine
		return false
	}
	until := sess.reauthUntil
	if until.IsZero() {
		until = sess.reauthAt.Add(StepUpWindow)
	}
	// If an administrator lowered the maximum after the proof was recorded,
	// enforce the stricter ceiling immediately.
	if maxSecs := s.StepUpMaxSeconds(); maxSecs > 0 {
		capUntil := sess.reauthAt.Add(time.Duration(maxSecs) * time.Second)
		if until.After(capUntil) {
			until = capUntil
		}
	}
	return !now.After(until)
}

// RequireStepUp lets a request through only if its session proved the password
// (and the second factor) within its step-up window; otherwise it answers 403
// with the code reauth_required. Use it inside Require, after the permission
// check, so that a user without the permission is refused rather than asked.
func (s *Service) RequireStepUp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsToken(r.Context()) {
			// A token never passes step-up, whatever permissions it has: the
			// actions that need a proof of the password are for a person.
			writeErrorCode(w, http.StatusForbidden, "this action needs a password confirmation, which an API token cannot give", StepUpUnavailableCode)
			return
		}
		sess, ok := sessionFrom(r.Context())
		if !ok || !s.recent(sess) {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": ErrReauthRequired.Error(),
				"code":  ReauthRequiredCode,
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Reauthenticate checks the password of the logged-in user, and a code (TOTP
// or recovery) when two-factor is on, and records the proof on the session of
// tokenHash for the default window (capped by the administrator maximum).
func (s *Service) Reauthenticate(ctx context.Context, u User, tokenHash, password, code string) (time.Time, error) {
	return s.ReauthenticateFor(ctx, u, session{tokenHash: tokenHash}, password, code, 0, false)
}

// ReauthenticateFor checks the password (and second factor when on) and records
// the proof for the requested duration (or until sign-out when untilLogout is
// true), capped by the administrator's step-up maximum and the session expiry.
func (s *Service) ReauthenticateFor(ctx context.Context, u User, sess session, password, code string, duration time.Duration, untilLogout bool) (time.Time, error) {
	if duration < 0 {
		return time.Time{}, inputErr("step_up_duration_invalid", "duration_seconds must not be negative")
	}
	if err := s.checkPasswordFor(ctx, u, password, "re-authentication", CodeReauthentication); err != nil {
		return time.Time{}, err
	}
	if u.TwoFactor {
		if err := s.verifyRecoverable(ctx, u, code); err != nil {
			return time.Time{}, err
		}
	}
	s.clearFailures(s.twoFactorKey(u.ID))
	now := s.now()
	until, detail := s.resolveStepUpUntil(now, sess.expiresAt, duration, untilLogout)
	if err := s.store.markReauth(ctx, sess.tokenHash, now, until); err != nil {
		return time.Time{}, err
	}
	s.audit(ctx, u.Username, EventReauth, u.Username, detail)
	return until, nil
}

// resolveStepUpUntil computes the expiry and audit detail of a step-up proof,
// enforcing the administrator maximum and session expiry.
func (s *Service) resolveStepUpUntil(now, sessionExpires time.Time, requested time.Duration, untilLogout bool) (time.Time, string) {
	maxSecs := s.StepUpMaxSeconds()
	maxDur := time.Duration(maxSecs) * time.Second

	if untilLogout {
		if maxSecs == 0 {
			if !sessionExpires.IsZero() {
				return sessionExpires, "until_logout"
			}
			return now.Add(SessionTTL), "until_logout"
		}
		// Admin set a finite ceiling: cap "until logout" to the admin maximum.
		until := now.Add(maxDur)
		if !sessionExpires.IsZero() && until.After(sessionExpires) {
			return sessionExpires, "until_logout"
		}
		return until, maxDur.String()
	}

	d := requested
	if d <= 0 {
		d = StepUpWindow
	}
	if maxSecs > 0 && d > maxDur {
		d = maxDur
	}
	until := now.Add(d)
	if !sessionExpires.IsZero() && until.After(sessionExpires) {
		return sessionExpires, "until_logout"
	}
	return until, d.Round(time.Second).String()
}

// handleReauth is POST /api/account/reauth.
func (s *Service) handleReauth(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password        string `json:"password"`
		Code            string `json:"code"`
		DurationSeconds int    `json:"duration_seconds"`
		UntilLogout     bool   `json:"until_logout"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.DurationSeconds < 0 {
		s.fail(w, inputErr("step_up_duration_invalid", "duration_seconds must not be negative"))
		return
	}
	user, _ := UserFrom(r.Context())
	if user.TwoFactor && strings.TrimSpace(req.Code) == "" {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "enter the code of your authenticator app, or a recovery code",
			"code":  CodeRequiredCode,
		})
		return
	}
	sess, _ := sessionFrom(r.Context())
	until, err := s.ReauthenticateFor(r.Context(), user, sess, req.Password, req.Code, time.Duration(req.DurationSeconds)*time.Second, req.UntilLogout)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reauth_until": until})
}
