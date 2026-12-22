package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// removesAnAdmin is true, in a statement about one row of users, when that
// change cannot leave the hub without an enabled admin: the user is not an
// enabled admin, or another enabled admin exists.
const removesAnAdmin = `(users.role <> 'admin' OR users.disabled = 1 OR EXISTS (
	SELECT 1 FROM users o WHERE o.id <> users.id AND o.role = 'admin' AND o.disabled = 0))`

func (s store) listUsers(ctx context.Context) ([]User, error) {
	rows, err := s.read().QueryContext(ctx, `SELECT id, username, role, created_at, disabled, `+hasTwoFactor+` FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	users := []User{}
	for rows.Next() {
		var (
			u       User
			created string
		)
		if err := rows.Scan(&u.ID, &u.Username, &u.Role, &created, &u.Disabled, &u.TwoFactor); err != nil {
			return nil, err
		}
		u.CreatedAt, _ = time.Parse(timeLayout, created)
		users = append(users, u)
	}
	return users, rows.Err()
}

// UserListing is one row of the Accounts table: the account and the profile of
// #864 (the names, the email and whether it has a picture), so the table does
// not ask the hub once for each account (#900). It is the answer of
// GET /api/users, which needs users.manage; the email is only there for
// someone who holds it.
type UserListing struct {
	User
	Profile
}

// listUsersWithProfiles lists the accounts with their profile in one read.
func (s store) listUsersWithProfiles(ctx context.Context) ([]UserListing, error) {
	rows, err := s.read().QueryContext(ctx, `SELECT users.id, users.username, users.role, users.created_at, users.disabled, `+hasTwoFactor+`,
		COALESCE(p.first_name, ''), COALESCE(p.last_name, ''), COALESCE(p.email, ''), CASE WHEN p.picture IS NULL THEN 0 ELSE 1 END, COALESCE(p.updated_at, '')
		FROM users LEFT JOIN user_profiles p ON p.user_id = users.id ORDER BY users.username`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []UserListing{}
	for rows.Next() {
		var (
			l       UserListing
			created string
			has     int
			at      string
		)
		if err := rows.Scan(&l.ID, &l.Username, &l.Role, &created, &l.Disabled, &l.TwoFactor, &l.FirstName, &l.LastName, &l.Email, &has, &at); err != nil {
			return nil, err
		}
		l.CreatedAt, _ = time.Parse(timeLayout, created)
		l.HasPicture = has == 1
		if t, err := time.Parse(time.RFC3339Nano, at); err == nil && l.HasPicture {
			l.PictureVersion = t.UnixMilli()
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s store) createUser(ctx context.Context, username, hash string, role Role, now time.Time) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	err = tx.QueryRowContext(ctx,
		`INSERT INTO users (username, password_hash, role, created_at) VALUES (?, ?, ?, ?) RETURNING id`,
		username, hash, string(role), now.UTC().Format(timeLayout)).Scan(&id)
	if err != nil {
		if storage.IsUniqueViolation(err) {
			return User{}, ErrUserExists
		}
		return User{}, fmt.Errorf("create user: %w", err)
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "users", map[string]any{"id": id}); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return User{ID: id, Username: username, Role: role, CreatedAt: now.UTC()}, nil
}

// changeUser runs an UPDATE or DELETE on one user and tells apart an unknown
// user (ErrUserNotFound) from a refused change (ErrLastAdmin).
func (s store) changeUser(ctx context.Context, id int64, isDelete bool, query string, args ...any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if isDelete {
			if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{}, "users", map[string]any{"id": id}); err != nil {
				return err
			}
		} else {
			if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{}, "users", map[string]any{"id": id}); err != nil {
				return err
			}
		}
		return tx.Commit()
	}
	var one int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return err
	}
	return ErrLastAdmin
}

func (s store) setRole(ctx context.Context, id int64, role Role) error {
	if role == RoleAdmin {
		return s.changeUser(ctx, id, false, `UPDATE users SET role = 'admin' WHERE id = ?`, id)
	}
	return s.changeUser(ctx, id, false, `UPDATE users SET role = ? WHERE id = ? AND `+removesAnAdmin, string(role), id)
}

func (s store) setDisabled(ctx context.Context, id int64, disabled bool) error {
	if !disabled {
		return s.changeUser(ctx, id, false, `UPDATE users SET disabled = 0 WHERE id = ?`, id)
	}
	return s.changeUser(ctx, id, false, `UPDATE users SET disabled = 1 WHERE id = ? AND `+removesAnAdmin, id)
}

func (s store) deleteUser(ctx context.Context, id int64) error {
	return s.changeUser(ctx, id, true, `DELETE FROM users WHERE id = ? AND `+removesAnAdmin, id)
}

func (s store) setPassword(ctx context.Context, id int64, hash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{}, "users", map[string]any{"id": id}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s store) passwordHash(ctx context.Context, id int64) (string, error) {
	var hash string
	err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, id).Scan(&hash)
	return hash, err
}

// deleteSessionsOf ends every session of the user except the one whose token
// hash is keep (which may be empty).
func (s store) deleteSessionsOf(ctx context.Context, userID int64, keep string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := storage.RecordWhereDeletes(ctx, tx, storage.RecordOptions{}, "sessions", []string{"token_hash"}, `user_id = ? AND token_hash <> ?`, userID, keep); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, keep); err != nil {
		return err
	}
	return tx.Commit()
}

// sessionIDLen is how much of the token hash identifies a session in the API.
// It reveals nothing that could be used as a session token.
const sessionIDLen = 16

// SessionInfo is a login session as shown to its owner.
type SessionInfo struct {
	ID         string    `json:"id"`
	RemoteAddr string    `json:"remote_addr"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	// Current is true for the session that made the request.
	Current bool `json:"current"`
}

func (s store) listSessions(ctx context.Context, userID int64, now time.Time, currentHash string) ([]SessionInfo, error) {
	rows, err := s.read().QueryContext(ctx,
		`SELECT token_hash, remote_addr, user_agent, created_at, last_used_at, expires_at
		 FROM sessions WHERE user_id = ? AND expires_at > ? ORDER BY last_used_at DESC`,
		userID, now.UTC().Format(timeLayout))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []SessionInfo{}
	for rows.Next() {
		var (
			hash, created, used, expires string
			si                           SessionInfo
		)
		if err := rows.Scan(&hash, &si.RemoteAddr, &si.UserAgent, &created, &used, &expires); err != nil {
			return nil, err
		}
		si.ID = hash[:sessionIDLen]
		si.Current = hash == currentHash
		si.CreatedAt, _ = time.Parse(timeLayout, created)
		si.LastUsedAt, _ = time.Parse(timeLayout, used)
		si.ExpiresAt, _ = time.Parse(timeLayout, expires)
		list = append(list, si)
	}
	return list, rows.Err()
}

// deleteSessionByID ends one session of the user, found by its API id.
func (s store) deleteSessionByID(ctx context.Context, userID int64, id string) error {
	if len(id) != sessionIDLen {
		return ErrSessionNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var tokenHash string
	err = tx.QueryRowContext(ctx,
		`DELETE FROM sessions WHERE user_id = ? AND substr(token_hash, 1, ?) = ? RETURNING token_hash`, userID, sessionIDLen, id).Scan(&tokenHash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSessionNotFound
	}
	if err != nil {
		return err
	}
	if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{}, "sessions", map[string]any{"token_hash": tokenHash}); err != nil {
		return err
	}
	return tx.Commit()
}

// touchSession records that the session was used, at most once a minute.
func (s store) touchSession(ctx context.Context, tokenHash string, now time.Time) {
	if s.isFrozen() {
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE sessions SET last_used_at = ? WHERE token_hash = ? AND last_used_at < ?`,
		now.UTC().Format(timeLayout), tokenHash, now.Add(-sessionTouchEvery).UTC().Format(timeLayout))
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "sessions", map[string]any{"token_hash": tokenHash}); err != nil {
			return
		}
	}
	_ = tx.Commit()
}

// AuditEntry is one recorded account event.
type AuditEntry struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Event  string    `json:"event"`
	Target string    `json:"target"`
	Remote string    `json:"remote"`
	Detail string    `json:"detail"`
	// Code and Args say what Detail says, for a translation: the code names
	// the form ("from_to") and Args fills it. Both are empty for an entry
	// that has no code, and Detail is then all there is (#368).
	Code string            `json:"code,omitempty"`
	Args map[string]string `json:"args,omitempty"`
}

// addAudit writes one event. It never deletes anything: old events are removed
// by pruneAudit, on a timer (see audit.go).
func (s store) addAudit(ctx context.Context, e AuditEntry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	if err := tx.QueryRowContext(ctx,
		`INSERT INTO audit_log (at, actor, event, target, remote, detail, detail_code, detail_args) VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		e.At.UTC().Format(timeLayout), e.Actor, e.Event, e.Target, e.Remote, e.Detail, e.Code, encodeArgs(e.Args)).Scan(&id); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: e.At}, "audit_log", map[string]any{"id": id}); err != nil {
		return err
	}
	return tx.Commit()
}

// AuditFilter narrows the audit log (#565). The zero value matches everything.
type AuditFilter struct {
	// Actor is the exact account name.
	Actor string
	// Group is one of AuditGroups ("" for every event).
	Group string
	// Query is a text matched, ignoring case, anywhere in the actor, the
	// event, the target, the remote address and the detail.
	Query string
	// Events are exact event names. Together with Query an entry matches when
	// the text is found OR its event is one of these: the dashboard turns what
	// the person typed into the names of the events whose translated text
	// contains it, because the hub knows only the English names (#654).
	Events []string
	// Before, when positive, keeps only entries with a smaller id: the id of
	// the last entry of the page before, to read the next one.
	Before int64
}

func (s store) listAudit(ctx context.Context, f AuditFilter, limit int) ([]AuditEntry, error) {
	where := []string{"1 = 1"}
	var args []any
	if f.Before > 0 {
		where = append(where, "id < ?")
		args = append(args, f.Before)
	}
	if f.Actor != "" {
		where = append(where, "actor = ?")
		args = append(args, f.Actor)
	}
	if f.Group != "" {
		cond, a := groupClause(f.Group)
		where = append(where, cond)
		args = append(args, a...)
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	if q != "" || len(f.Events) > 0 {
		var any3 []string
		if q != "" {
			for _, col := range []string{"actor", "event", "target", "remote", "detail"} {
				any3 = append(any3, `LOWER(`+col+`) LIKE ? ESCAPE '\'`)
				args = append(args, "%"+likeEscape(q)+"%")
			}
		}
		if len(f.Events) > 0 {
			marks := strings.TrimSuffix(strings.Repeat("?,", len(f.Events)), ",")
			any3 = append(any3, "event IN ("+marks+")")
			for _, e := range f.Events {
				args = append(args, e)
			}
		}
		where = append(where, "("+strings.Join(any3, " OR ")+")")
	}
	args = append(args, limit)
	rows, err := s.read().QueryContext(ctx,
		`SELECT id, at, actor, event, target, remote, detail, detail_code, detail_args FROM audit_log WHERE `+
			strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []AuditEntry{}
	for rows.Next() {
		var (
			e    AuditEntry
			at   string
			args string
		)
		if err := rows.Scan(&e.ID, &at, &e.Actor, &e.Event, &e.Target, &e.Remote, &e.Detail, &e.Code, &args); err != nil {
			return nil, err
		}
		e.Args = decodeArgs(args)
		e.At, _ = time.Parse(timeLayout, at)
		list = append(list, e)
	}
	return list, rows.Err()
}
