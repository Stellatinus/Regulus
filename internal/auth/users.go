package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Audit events recorded by the service.
const (
	EventSetup          = "setup"
	EventLogin          = "login"
	EventLoginFailed    = "login_failed"
	EventUserCreated    = "user_created"
	EventRoleChanged    = "role_changed"
	EventUserDisabled   = "user_disabled"
	EventUserEnabled    = "user_enabled"
	EventUserDeleted    = "user_deleted"
	EventPasswordChange = "password_changed"
	EventPasswordFailed = "password_change_failed"
	EventSessionRevoked = "session_revoked"
)

// audit records an event. A failure to record it is logged and does not stop
// the action it describes.
func (s *Service) audit(ctx context.Context, actor, event, target, detail string) {
	s.auditClipped(ctx, actor, event, target, detail, maxAuditDetail)
}

// maxAuditDetail is how much of a detail is kept; maxAuditText is for a text
// that must be read again in full, such as a command to run (#691).
const (
	maxAuditDetail = 200
	maxAuditText   = 4000
)

// RecordText is RecordCode for a detail that must be kept in full. The text is
// written by the hub: no secret may be in it (SEC-12).
func (s *Service) RecordText(ctx context.Context, actor, event, target, detail, code string, kv ...string) {
	s.auditClipped(WithCode(ctx, code, kv...), actor, event, target, detail, maxAuditText)
}

func (s *Service) auditClipped(ctx context.Context, actor, event, target, detail string, maxDetail int) {
	e := AuditEntry{
		At:     s.now(),
		Actor:  clip(actor, 64),
		Event:  event,
		Target: clip(target, 64),
		Remote: clientFrom(ctx).Remote,
		Detail: clip(detail, maxDetail),
	}
	e.Code, e.Args = codeFrom(ctx)
	if err := s.store.addAudit(ctx, e); err != nil {
		s.log.Error("cannot record audit event", "event", event, "err", err)
	}
}

// Users lists all accounts, ordered by name.
func (s *Service) Users(ctx context.Context) ([]User, error) {
	return s.store.listUsers(ctx)
}

// UsersWithProfiles lists the accounts with their profile (names, email,
// picture): the answer of GET /api/users (#900).
func (s *Service) UsersWithProfiles(ctx context.Context) ([]UserListing, error) {
	return s.store.listUsersWithProfiles(ctx)
}

// CreateUser adds an account with an initial password. The caller must be an
// admin; that is checked by the HTTP layer.
func (s *Service) CreateUser(ctx context.Context, by User, username, password string, role Role) (User, error) {
	username = normalizeUsername(username)
	if err := validateCredentials(username, password); err != nil {
		return User{}, err
	}
	role = Role(strings.ToLower(strings.TrimSpace(string(role))))
	if err := s.mayGrant(ctx, by, role); err != nil {
		return User{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	u, err := s.store.createUser(ctx, username, hash, role, s.now())
	if err != nil {
		return User{}, err
	}
	s.RecordCode(ctx, by.Username, EventUserCreated, u.Username, "role "+string(role), CodeRole, "role", string(role))
	return u, nil
}

// UserChange lists the changes to an account; nil fields stay as they are.
type UserChange struct {
	Role     *Role
	Disabled *bool
}

// UpdateUser changes the role or the enabled state of an account. The last
// enabled admin cannot be demoted or disabled. Disabling an account ends its
// sessions.
func (s *Service) UpdateUser(ctx context.Context, by User, username string, ch UserChange) (User, error) {
	target, err := s.userByName(ctx, username)
	if err != nil {
		return User{}, err
	}
	if err := s.mayManage(ctx, by, target); err != nil {
		return User{}, err
	}
	if ch.Role != nil {
		next := Role(strings.ToLower(strings.TrimSpace(string(*ch.Role))))
		ch.Role = &next
		if err := s.mayGrant(ctx, by, next); err != nil {
			return User{}, err
		}
		if *ch.Role != target.Role {
			if err := s.store.setRole(ctx, target.ID, *ch.Role); err != nil {
				return User{}, err
			}
			s.RecordCode(ctx, by.Username, EventRoleChanged, target.Username, fmt.Sprintf("%s to %s", target.Role, *ch.Role), CodeFromTo, "from", string(target.Role), "to", string(*ch.Role))
			target.Role = *ch.Role
			s.revoke(Revocation{UserID: target.ID, Reason: "role_changed"})
		}
	}
	if ch.Disabled != nil && *ch.Disabled != target.Disabled {
		if err := s.store.setDisabled(ctx, target.ID, *ch.Disabled); err != nil {
			return User{}, err
		}
		event := EventUserEnabled
		if *ch.Disabled {
			event = EventUserDisabled
			if err := s.store.deleteSessionsOf(ctx, target.ID, ""); err != nil {
				return User{}, err
			}
			s.revoke(Revocation{UserID: target.ID, Reason: "account_disabled"})
		}
		s.audit(ctx, by.Username, event, target.Username, "")
		target.Disabled = *ch.Disabled
	}
	return target, nil
}

// DeleteUser removes an account and its sessions. The last enabled admin
// cannot be deleted.
func (s *Service) DeleteUser(ctx context.Context, by User, username string) error {
	target, err := s.userByName(ctx, username)
	if err != nil {
		return err
	}
	if err := s.mayManage(ctx, by, target); err != nil {
		return err
	}
	if err := s.store.deleteUser(ctx, target.ID); err != nil {
		return err
	}
	_ = s.store.deleteSessionsOf(ctx, target.ID, "") // also cascaded by the database
	s.revoke(Revocation{UserID: target.ID, Reason: "account_deleted"})
	s.audit(ctx, by.Username, EventUserDeleted, target.Username, "")
	return nil
}

func (s *Service) userByName(ctx context.Context, username string) (User, error) {
	u, _, err := s.store.userByName(ctx, normalizeUsername(username))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	return u, err
}

// ChangePassword sets a new password for the user after checking the current
// one, and ends all their other sessions (keepToken is the one to keep). Wrong
// current passwords count toward the rate limit, so a stolen session cannot be
// used to guess the password.
func (s *Service) ChangePassword(ctx context.Context, user User, keepToken, current, next string) error {
	att, allowed := s.begin(fmt.Sprintf("password:%d", user.ID))
	if !allowed {
		return ErrRateLimited
	}
	defer att.abandon()
	n := utf8.RuneCountInString(next)
	if n < minPasswordLen || n > maxPasswordLen {
		return inputErr("new_password_length", fmt.Sprintf("the new password must be %d to %d characters", minPasswordLen, maxPasswordLen), "min", minPasswordLen, "max", maxPasswordLen)
	}
	hash, err := s.store.passwordHash(ctx, user.ID)
	if err != nil {
		return err
	}
	ok, verr := VerifyPassword(hash, current)
	if errors.Is(verr, ErrBusy) {
		return ErrBusy
	}
	if !ok {
		att.failed()
		s.audit(ctx, user.Username, EventPasswordFailed, user.Username, "")
		return ErrWrongPassword
	}
	att.succeeded()
	newHash, err := HashPassword(next)
	if err != nil {
		return err
	}
	if err := s.store.setPassword(ctx, user.ID, newHash); err != nil {
		return err
	}
	if err := s.store.deleteSessionsOf(ctx, user.ID, hashToken(keepToken)); err != nil {
		return err
	}
	s.revoke(Revocation{UserID: user.ID, Reason: "password_changed"})
	s.RecordCode(ctx, user.Username, EventPasswordChange, user.Username, "other sessions ended", CodeOtherSessionsEnded)
	return nil
}

// Sessions lists the active sessions of the user; currentToken marks the one
// that made the request.
func (s *Service) Sessions(ctx context.Context, user User, currentToken string) ([]SessionInfo, error) {
	return s.store.listSessions(ctx, user.ID, s.now(), hashToken(currentToken))
}

// RevokeSession ends one session of the user, by the id shown in Sessions.
func (s *Service) RevokeSession(ctx context.Context, user User, id string) error {
	if err := s.store.deleteSessionByID(ctx, user.ID, id); err != nil {
		return err
	}
	s.revoke(Revocation{UserID: user.ID, Reason: "session_revoked"})
	s.audit(ctx, user.Username, EventSessionRevoked, user.Username, "")
	return nil
}

// Audit returns the most recent account events, newest first.
func (s *Service) Audit(ctx context.Context, limit int) ([]AuditEntry, error) {
	return s.AuditFiltered(ctx, AuditFilter{}, limit)
}

// AuditFiltered returns the events that match f, newest first (#565). Filters
// run in the database, so they reach every entry the hub still keeps.
func (s *Service) AuditFiltered(ctx context.Context, f AuditFilter, limit int) ([]AuditEntry, error) {
	limit = min(max(limit, 1), 500)
	f.Query = clip(f.Query, 200)
	return s.store.listAudit(ctx, f, limit)
}

func usernameForAudit(u string) string { return strings.ToLower(clip(strings.TrimSpace(u), 64)) }

// Record adds an event to the audit log on behalf of the other parts of the
// hub. The remote address is taken from the context (see WithClient).
func (s *Service) Record(ctx context.Context, actor, event, target, detail string) {
	s.audit(ctx, actor, event, target, detail)
}

// RecordChecked adds an event to the audit log and reports whether persisting
// the audit row succeeded (#1333).
func (s *Service) RecordChecked(ctx context.Context, actor, event, target, detail string) error {
	e := AuditEntry{
		At:     s.now(),
		Actor:  clip(actor, 64),
		Event:  event,
		Target: clip(target, 64),
		Remote: clientFrom(ctx).Remote,
		Detail: clip(detail, maxAuditDetail),
	}
	e.Code, e.Args = codeFrom(ctx)
	if err := s.store.addAudit(ctx, e); err != nil {
		s.log.Error("cannot record audit event", "event", event, "err", err)
		return err
	}
	return nil
}
