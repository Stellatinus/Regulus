package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// Role is the name of a built-in or custom role (see permissions.go).
type Role string

// User is a local account.
type User struct {
	ID        int64     `json:"-"`
	Username  string    `json:"username"`
	Role      Role      `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	// Disabled accounts cannot log in and have no sessions.
	Disabled bool `json:"disabled"`
	// TwoFactor is true when the user confirmed a second factor (TOTP).
	TwoFactor bool `json:"two_factor"`
	// Permissions are what the role allows. Only users that come from a
	// session carry them.
	Permissions []string `json:"permissions,omitempty"`
}

// hasTwoFactor is the SQL expression for User.TwoFactor, for a query on users.
const hasTwoFactor = `EXISTS (SELECT 1 FROM user_totp t WHERE t.user_id = users.id AND t.confirmed_at IS NOT NULL)`

// Errors returned by the store and the service.
var (
	ErrSetupDone          = errors.New("setup was already completed")
	ErrBadSetupToken      = errors.New("invalid setup token")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrRateLimited        = errors.New("too many failed attempts, try again later")
	ErrUnauthenticated    = errors.New("authentication required")
	ErrForbidden          = errors.New("you are not allowed to do this")
	ErrUserNotFound       = errors.New("user not found")
	ErrUserExists         = errors.New("a user with this name already exists")
	ErrLastAdmin          = errors.New("this would leave the hub without an enabled admin")
	ErrWrongPassword      = errors.New("the current password is incorrect")
	ErrSessionNotFound    = errors.New("session not found")
)

// timeLayout is a fixed-width UTC format, so timestamps sort correctly as text
// (time.RFC3339Nano drops trailing zeros, which breaks the order).
const timeLayout = "2006-01-02T15:04:05.000000000Z"

// store reads and writes the tables of this package. db is the pool that
// writes; rd, if set, is a pool for reads that need not see a transaction of
// their own (storage.HubDB.Read), so that checking a session does not wait
// behind a write.
type store struct {
	db *sql.DB
	rd *sql.DB
	// frozen, when set and true, stops the writes a read makes as a side
	// effect (when a session or token was last used, the cleanup of expired
	// sessions): the hub sets it while it copies its database (#124).
	frozen *atomic.Bool
}

func (s store) isFrozen() bool { return s.frozen != nil && s.frozen.Load() }

// read returns the pool for plain reads.
func (s store) read() *sql.DB {
	if s.rd != nil {
		return s.rd
	}
	return s.db
}

func (s store) countUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// createFirstAdmin inserts the admin only if there is no user yet, in a single
// statement, so two concurrent setups cannot both succeed.
func (s store) createFirstAdmin(ctx context.Context, username, hash string, now time.Time) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	err = tx.QueryRowContext(ctx,
		`INSERT INTO users (username, password_hash, role, created_at)
		 SELECT CAST(? AS TEXT), CAST(? AS TEXT), 'admin', CAST(? AS TEXT) WHERE NOT EXISTS (SELECT 1 FROM users)
		 RETURNING id`,
		username, hash, now.UTC().Format(timeLayout)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrSetupDone
	}
	if err != nil {
		return User{}, fmt.Errorf("create admin: %w", err)
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "users", map[string]any{"id": id}); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return User{ID: id, Username: username, Role: RoleAdmin, CreatedAt: now.UTC()}, nil
}

// userByName returns the user and the stored password hash. The error is
// sql.ErrNoRows for an unknown user.
func (s store) userByName(ctx context.Context, username string) (User, string, error) {
	var (
		u       User
		hash    string
		created string
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, username, role, created_at, disabled, `+hasTwoFactor+`, password_hash FROM users WHERE username = ?`, username).
		Scan(&u.ID, &u.Username, &u.Role, &created, &u.Disabled, &u.TwoFactor, &hash)
	if err != nil {
		return User{}, "", err
	}
	u.CreatedAt, _ = time.Parse(timeLayout, created)
	return u, hash, nil
}

// sessionRecord holds the timestamps read for a valid session.
type sessionRecord struct {
	lastUsed    time.Time
	expiresAt   time.Time
	reauthAt    time.Time
	reauthUntil time.Time
}

func (s store) createSession(ctx context.Context, tokenHash string, userID int64, now, expires, reauthUntil time.Time, c Client) error {
	at := now.UTC().Format(timeLayout)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at, remote_addr, user_agent, last_used_at, reauth_at, reauth_until)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tokenHash, userID, at, expires.UTC().Format(timeLayout), c.Remote, c.UserAgent, at, at, reauthUntil.UTC().Format(timeLayout)); err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "sessions", map[string]any{"token_hash": tokenHash}); err != nil {
		return err
	}
	return tx.Commit()
}

// sessionUser returns the user of a session that has not expired, and its
// timestamps (last used, expiry, and when it last proved the password and
// until when that proof lasts; zero reauthAt means never, zero reauthUntil
// falls back to reauthAt + StepUpWindow).
func (s store) sessionUser(ctx context.Context, tokenHash string, now time.Time) (User, sessionRecord, error) {
	var (
		u                          User
		created, expires, lastUsed string
		reauth, reauthUntil        sql.NullString
	)
	err := s.read().QueryRowContext(ctx,
		`SELECT users.id, users.username, users.role, users.created_at, s.expires_at, s.last_used_at, s.reauth_at, s.reauth_until, `+hasTwoFactor+`
		 FROM sessions s JOIN users ON users.id = s.user_id WHERE s.token_hash = ? AND users.disabled = 0`, tokenHash).
		Scan(&u.ID, &u.Username, &u.Role, &created, &expires, &lastUsed, &reauth, &reauthUntil, &u.TwoFactor)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, sessionRecord{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, sessionRecord{}, err
	}
	exp, err := time.Parse(timeLayout, expires)
	if err != nil || !now.Before(exp) {
		return User{}, sessionRecord{}, ErrUnauthenticated
	}
	u.CreatedAt, _ = time.Parse(timeLayout, created)
	rec := sessionRecord{expiresAt: exp}
	rec.lastUsed, _ = time.Parse(timeLayout, lastUsed)
	if reauth.Valid {
		rec.reauthAt, _ = time.Parse(timeLayout, reauth.String)
	}
	if reauthUntil.Valid {
		rec.reauthUntil, _ = time.Parse(timeLayout, reauthUntil.String)
	}
	return u, rec, nil
}

// markReauth records that the user of the session proved the password again
// and until when that proof lasts.
func (s store) markReauth(ctx context.Context, tokenHash string, now, until time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE sessions SET reauth_at = ?, reauth_until = ? WHERE token_hash = ?`,
		now.UTC().Format(timeLayout), until.UTC().Format(timeLayout), tokenHash)
	if err != nil {
		return fmt.Errorf("record re-authentication: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrUnauthenticated
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "sessions", map[string]any{"token_hash": tokenHash}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s store) deleteSession(ctx context.Context, tokenHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{}, "sessions", map[string]any{"token_hash": tokenHash}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// sessionOwner returns the account of a login session, or 0 when there is no
// such session.
func (s store) sessionOwner(ctx context.Context, tokenHash string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT user_id FROM sessions WHERE token_hash = ?`, tokenHash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (s store) deleteExpiredSessions(ctx context.Context, now time.Time) error {
	if s.isFrozen() {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := storage.RecordWhereDeletes(ctx, tx, storage.RecordOptions{Now: now}, "sessions", []string{"token_hash"}, `expires_at <= ?`, now.UTC().Format(timeLayout)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.UTC().Format(timeLayout)); err != nil {
		return err
	}
	return tx.Commit()
}
