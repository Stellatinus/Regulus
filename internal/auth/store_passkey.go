package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// passkeyRow is one stored passkey.
type passkeyRow struct {
	id         string
	name       string
	credential []byte // the credential record as go-webauthn returns it, in JSON
	signCount  int64
	transports string
	createdAt  time.Time
	lastUsedAt time.Time // zero for never
	userID     int64
}

// passkeysOf returns the passkeys of a user, oldest first.
func (s store) passkeysOf(ctx context.Context, userID int64) ([]passkeyRow, error) {
	rows, err := s.read().QueryContext(ctx,
		`SELECT id, name, credential, sign_count, transports, created_at, last_used_at FROM user_passkeys WHERE user_id = ? ORDER BY created_at`,
		userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []passkeyRow
	for rows.Next() {
		var (
			row              passkeyRow
			created, lastUse sql.NullString
		)
		if err := rows.Scan(&row.id, &row.name, &row.credential, &row.signCount, &row.transports, &created, &lastUse); err != nil {
			return nil, err
		}
		row.createdAt, _ = time.Parse(timeLayout, created.String)
		if lastUse.Valid {
			row.lastUsedAt, _ = time.Parse(timeLayout, lastUse.String)
		}
		row.userID = userID
		list = append(list, row)
	}
	return list, rows.Err()
}

// passkeyByID returns one passkey of any user, by credential id.
func (s store) passkeyByID(ctx context.Context, id string) (passkeyRow, error) {
	var (
		row              passkeyRow
		created, lastUse sql.NullString
	)
	err := s.read().QueryRowContext(ctx,
		`SELECT id, name, credential, sign_count, transports, created_at, last_used_at, user_id FROM user_passkeys WHERE id = ?`, id).
		Scan(&row.id, &row.name, &row.credential, &row.signCount, &row.transports, &created, &lastUse, &row.userID)
	if errors.Is(err, sql.ErrNoRows) {
		return passkeyRow{}, ErrPasskeyNotFound
	}
	if err != nil {
		return passkeyRow{}, err
	}
	row.createdAt, _ = time.Parse(timeLayout, created.String)
	if lastUse.Valid {
		row.lastUsedAt, _ = time.Parse(timeLayout, lastUse.String)
	}
	return row, nil
}

// countPasskeys is how many passkeys a user has.
func (s store) countPasskeys(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.read().QueryRowContext(ctx, `SELECT COUNT(*) FROM user_passkeys WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

func (s store) insertPasskey(ctx context.Context, row passkeyRow) error {
	var lastUse any
	if !row.lastUsedAt.IsZero() {
		lastUse = row.lastUsedAt.UTC().Format(timeLayout)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO user_passkeys (id, user_id, name, credential, sign_count, transports, created_at, last_used_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		row.id, row.userID, row.name, string(row.credential), row.signCount, row.transports, row.createdAt.UTC().Format(timeLayout), lastUse); err != nil {
		return fmt.Errorf("save passkey: %w", err)
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{}, "user_passkeys", map[string]any{"id": row.id}); err != nil {
		return err
	}
	return tx.Commit()
}

// usePasskey records a successful sign-in and the new sign counter.
func (s store) usePasskey(ctx context.Context, id string, signCount int64, credential []byte, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE user_passkeys SET sign_count = ?, credential = ?, last_used_at = ? WHERE id = ?`,
		signCount, string(credential), now.UTC().Format(timeLayout), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "user_passkeys", map[string]any{"id": id}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// deletePasskey removes one passkey of a user; false if there was none.
func (s store) deletePasskey(ctx context.Context, userID int64, id string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM user_passkeys WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{}, "user_passkeys", map[string]any{"id": id}); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return n > 0, nil
}

// deletePasskeysOf removes every passkey of a user (a password reset, which
// must also take away a passkey that someone else registered).
func (s store) deletePasskeysOf(ctx context.Context, userID int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := storage.RecordWhereDeletes(ctx, tx, storage.RecordOptions{}, "user_passkeys", []string{"id"}, `user_id = ?`, userID); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM user_passkeys WHERE user_id = ?`, userID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// putCeremony stores a ceremony in progress.
func (s store) putCeremony(ctx context.Context, tokenHash, kind string, userID int64, session []byte, expires, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Housekeeping: a ceremony that nobody finished is never read again.
	if err := storage.RecordWhereDeletes(ctx, tx, storage.RecordOptions{Now: now}, "passkey_ceremonies", []string{"token_hash"}, `expires_at <= ?`, now.UTC().Format(timeLayout)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM passkey_ceremonies WHERE expires_at <= ?`, now.UTC().Format(timeLayout)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO passkey_ceremonies (token_hash, kind, user_id, session, expires_at) VALUES (?, ?, ?, ?, ?)`,
		tokenHash, kind, userID, string(session), expires.UTC().Format(timeLayout)); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "passkey_ceremonies", map[string]any{"token_hash": tokenHash}); err != nil {
		return err
	}
	return tx.Commit()
}

// takeCeremony reads and removes a ceremony; it is used once. An unknown or
// expired one returns ErrPasskeyCeremony.
func (s store) takeCeremony(ctx context.Context, tokenHash string, now time.Time) (kind string, userID int64, session []byte, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var expires string
	err = tx.QueryRowContext(ctx,
		`DELETE FROM passkey_ceremonies WHERE token_hash = ? RETURNING kind, user_id, session, expires_at`,
		tokenHash).Scan(&kind, &userID, &session, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil, ErrPasskeyCeremony
	}
	if err != nil {
		return "", 0, nil, err
	}
	if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{Now: now}, "passkey_ceremonies", map[string]any{"token_hash": tokenHash}); err != nil {
		return "", 0, nil, err
	}
	if err := tx.Commit(); err != nil {
		return "", 0, nil, err
	}
	exp, perr := time.Parse(timeLayout, expires)
	if perr != nil || !now.Before(exp) {
		return "", 0, nil, ErrPasskeyCeremony
	}
	return kind, userID, session, nil
}
