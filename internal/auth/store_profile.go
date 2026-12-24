package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// Profile is what an account says about its person (#864, #865): the names,
// an email address, whether there is a picture, and the user's time zone and
// notification quiet hours. All of it is optional.
type Profile struct {
	FirstName  string `json:"first_name"`
	LastName   string `json:"last_name"`
	Email      string `json:"email"`
	Timezone   string `json:"timezone"`
	QuietStart string `json:"quiet_start"`
	QuietEnd   string `json:"quiet_end"`
	HasPicture bool   `json:"has_picture"`
	// PictureVersion changes with the picture, so the dashboard can show a new
	// one without keeping the old one in its cache.
	PictureVersion int64 `json:"picture_version,omitempty"`
}

// profile reads a user's profile; a user with no row has an empty one.
func (s store) profile(ctx context.Context, userID int64) (Profile, error) {
	var p Profile
	var has int
	var at string
	err := s.read().QueryRowContext(ctx,
		`SELECT first_name, last_name, email, timezone, quiet_start, quiet_end, CASE WHEN picture IS NULL THEN 0 ELSE 1 END, updated_at FROM user_profiles WHERE user_id = ?`, userID).
		Scan(&p.FirstName, &p.LastName, &p.Email, &p.Timezone, &p.QuietStart, &p.QuietEnd, &has, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, nil
	}
	if err != nil {
		return Profile{}, err
	}
	p.HasPicture = has == 1
	if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
		p.PictureVersion = t.UnixMilli()
	}
	return p, nil
}

// saveProfile writes the names, email, time zone and quiet hours, and leaves
// the picture as it is.
func (s store) saveProfile(ctx context.Context, userID int64, p Profile, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO user_profiles (user_id, first_name, last_name, email, timezone, quiet_start, quiet_end, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (user_id) DO UPDATE SET first_name = excluded.first_name, last_name = excluded.last_name, email = excluded.email, timezone = excluded.timezone, quiet_start = excluded.quiet_start, quiet_end = excluded.quiet_end, updated_at = excluded.updated_at`,
		userID, p.FirstName, p.LastName, p.Email, p.Timezone, p.QuietStart, p.QuietEnd, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "user_profiles", map[string]any{"user_id": userID}); err != nil {
		return err
	}
	return tx.Commit()
}

// savePicture stores the checked image of a user.
func (s store) savePicture(ctx context.Context, userID int64, data []byte, contentType string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO user_profiles (user_id, picture, picture_type, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (user_id) DO UPDATE SET picture = excluded.picture, picture_type = excluded.picture_type, updated_at = excluded.updated_at`,
		userID, data, contentType, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "user_profiles", map[string]any{"user_id": userID}); err != nil {
		return err
	}
	return tx.Commit()
}

// removePicture deletes the picture; true when there was one.
func (s store) removePicture(ctx context.Context, userID int64, now time.Time) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE user_profiles SET picture = NULL, picture_type = '', updated_at = ? WHERE user_id = ? AND picture IS NOT NULL`,
		now.UTC().Format(time.RFC3339Nano), userID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "user_profiles", map[string]any{"user_id": userID}); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return n > 0, nil
}

// picture reads a user's image; ErrNoPicture when there is none.
func (s store) picture(ctx context.Context, userID int64) ([]byte, string, error) {
	var data []byte
	var kind string
	err := s.read().QueryRowContext(ctx, `SELECT picture, picture_type FROM user_profiles WHERE user_id = ? AND picture IS NOT NULL`, userID).Scan(&data, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNoPicture
	}
	return data, kind, err
}
